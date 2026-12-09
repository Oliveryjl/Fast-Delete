package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	commandName = "fast-delete"
	version     = "2.0.0"
)

type options struct {
	workers     int
	scanWorkers int
	keepRoot    bool
	dryRun      bool
	force       bool
	retries     int
}

type result struct {
	Files   uint64
	Dirs    uint64
	Skipped int
	Errors  uint64
	Samples []error
}

type dirTask struct {
	path   string
	depth  int
	remove bool
}

// dirQueue is an unbounded work queue. A bounded channel can deadlock when all
// directory scanners discover children at the same time and block on sends.
type dirQueue struct {
	mu      sync.Mutex
	ready   *sync.Cond
	tasks   []dirTask
	head    int
	pending int
	closed  bool
}

func newDirQueue(tasks []dirTask) *dirQueue {
	q := &dirQueue{tasks: tasks, pending: len(tasks)}
	q.ready = sync.NewCond(&q.mu)
	if len(tasks) == 0 {
		q.closed = true
	}
	return q
}

func (q *dirQueue) push(task dirTask) {
	q.mu.Lock()
	q.tasks = append(q.tasks, task)
	q.pending++
	q.ready.Signal()
	q.mu.Unlock()
}

func (q *dirQueue) pop() (dirTask, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for q.head == len(q.tasks) && !q.closed {
		q.ready.Wait()
	}
	if q.closed {
		return dirTask{}, false
	}
	task := q.tasks[q.head]
	q.tasks[q.head] = dirTask{}
	q.head++
	return task, true
}

func (q *dirQueue) done() {
	q.mu.Lock()
	q.pending--
	if q.pending == 0 {
		q.closed = true
		q.tasks = nil
		q.ready.Broadcast()
	}
	q.mu.Unlock()
}

type errorCollector struct {
	count uint64
	mu    sync.Mutex
	items []error
}

func (c *errorCollector) add(op, path string, err error) {
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return
	}
	n := atomic.AddUint64(&c.count, 1)
	if n > 8 {
		return
	}
	c.mu.Lock()
	c.items = append(c.items, fmt.Errorf("%s %q: %w", op, path, err))
	c.mu.Unlock()
}

func removeWithRetry(path string, isDir bool, retries int, force bool) error {
	var err error
	for attempt := 0; attempt <= retries; attempt++ {
		if isDir {
			err = removeDir(path)
		} else {
			err = removeFile(path)
		}
		if err == nil || errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if force && makeRemovable(path, isDir) == nil {
			if isDir {
				err = removeDir(path)
			} else {
				err = removeFile(path)
			}
			if err == nil || errors.Is(err, os.ErrNotExist) {
				return nil
			}
		}
		if attempt < retries {
			shift := attempt
			if shift > 6 {
				shift = 6
			}
			time.Sleep(time.Duration(1<<shift) * time.Millisecond)
		}
	}
	return err
}

func defaultWorkers() int {
	n := runtime.NumCPU() * 2
	if n < 8 {
		return 8
	}
	if n > 32 {
		return 32
	}
	return n
}

func removePaths(paths []string, opt options) result {
	var out result
	if opt.workers < 1 || opt.scanWorkers < 1 || len(paths) == 0 {
		return out
	}

	roots, files, skipped, initialErrors := prepareTargets(paths, opt.keepRoot)
	out.Skipped = skipped
	errs := &errorCollector{}
	for _, err := range initialErrors {
		errs.add("inspect", "", err)
	}

	queueSize := opt.workers * 64
	if queueSize < 256 {
		queueSize = 256
	}
	fileJobs := make(chan string, queueSize)
	var fileWG sync.WaitGroup
	var filesRemoved uint64
	fileWG.Add(opt.workers)
	for i := 0; i < opt.workers; i++ {
		go func() {
			defer fileWG.Done()
			var localRemoved uint64
			for path := range fileJobs {
				if opt.dryRun {
					localRemoved++
					continue
				}
				if err := removeWithRetry(path, false, opt.retries, opt.force); err != nil {
					errs.add("remove file", path, err)
				} else {
					localRemoved++
				}
			}
			atomic.AddUint64(&filesRemoved, localRemoved)
		}()
	}
	for _, path := range files {
		fileJobs <- path
	}

	queue := newDirQueue(roots)
	levelsByWorker := make([][][]string, opt.scanWorkers)
	var scanWG sync.WaitGroup
	scanWG.Add(opt.scanWorkers)
	for worker := 0; worker < opt.scanWorkers; worker++ {
		go func(worker int) {
			defer scanWG.Done()
			levels := make([][]string, 1)
			for {
				task, ok := queue.pop()
				if !ok {
					break
				}
				if task.remove {
					for len(levels) <= task.depth {
						levels = append(levels, nil)
					}
					levels[task.depth] = append(levels[task.depth], task.path)
				}
				scanDirectory(task, queue, fileJobs, errs)
				queue.done()
			}
			levelsByWorker[worker] = levels
		}(worker)
	}
	scanWG.Wait()
	close(fileJobs)
	fileWG.Wait()
	out.Files = atomic.LoadUint64(&filesRemoved)

	levels := mergeLevels(levelsByWorker)
	var dirsRemoved uint64
	if opt.dryRun {
		for _, level := range levels {
			dirsRemoved += uint64(len(level))
		}
	} else {
		dirQueueSize := opt.workers * 8
		if dirQueueSize < 64 {
			dirQueueSize = 64
		}
		dirJobs := make(chan string, dirQueueSize)
		var dirWorkers sync.WaitGroup
		var levelWG sync.WaitGroup
		dirWorkers.Add(opt.workers)
		for i := 0; i < opt.workers; i++ {
			go func() {
				defer dirWorkers.Done()
				var localRemoved uint64
				for path := range dirJobs {
					if err := removeWithRetry(path, true, opt.retries, opt.force); err != nil {
						errs.add("remove directory", path, err)
					} else {
						localRemoved++
					}
					levelWG.Done()
				}
				atomic.AddUint64(&dirsRemoved, localRemoved)
			}()
		}
		for depth := len(levels) - 1; depth >= 0; depth-- {
			levelWG.Add(len(levels[depth]))
			for _, path := range levels[depth] {
				dirJobs <- path
			}
			levelWG.Wait()
		}
		close(dirJobs)
		dirWorkers.Wait()
	}
	out.Dirs = atomic.LoadUint64(&dirsRemoved)
	out.Errors = atomic.LoadUint64(&errs.count)
	out.Samples = errs.items
	return out
}

func scanDirectory(task dirTask, queue *dirQueue, fileJobs chan<- string, errs *errorCollector) {
	dir, err := os.Open(task.path)
	if err != nil {
		errs.add("open directory", task.path, err)
		return
	}
	defer dir.Close()

	const batchSize = 512
	for {
		entries, readErr := dir.ReadDir(batchSize)
		for _, entry := range entries {
			path := filepath.Join(task.path, entry.Name())
			if entry.Type()&os.ModeSymlink == 0 && entry.IsDir() {
				queue.push(dirTask{path: path, depth: task.depth + 1, remove: true})
			} else {
				fileJobs <- path
			}
		}
		if errors.Is(readErr, io.EOF) {
			return
		}
		if readErr != nil {
			errs.add("read directory", task.path, readErr)
			return
		}
	}
}

func mergeLevels(all [][][]string) [][]string {
	maxDepth := 0
	for _, levels := range all {
		if len(levels) > maxDepth {
			maxDepth = len(levels)
		}
	}
	merged := make([][]string, maxDepth)
	for _, levels := range all {
		for depth, paths := range levels {
			merged[depth] = append(merged[depth], paths...)
		}
	}
	return merged
}

func prepareTargets(paths []string, keepRoot bool) (dirs []dirTask, files []string, skipped int, errs []error) {
	type target struct {
		path  string
		isDir bool
	}
	targets := make([]target, 0, len(paths))
	seen := make(map[string]struct{}, len(paths))
	for _, input := range paths {
		path, err := filepath.Abs(input)
		if err != nil {
			errs = append(errs, fmt.Errorf("%q: %w", input, err))
			continue
		}
		path = filepath.Clean(path)
		key := path
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key)
		}
		if _, exists := seen[key]; exists {
			skipped++
			continue
		}
		seen[key] = struct{}{}
		info, err := os.Lstat(path)
		if err != nil {
			errs = append(errs, fmt.Errorf("%q: %w", path, err))
			continue
		}
		isDir := info.IsDir()
		if isDir && filepath.Dir(path) == path {
			errs = append(errs, fmt.Errorf("refusing to remove filesystem root %q", path))
			continue
		}
		targets = append(targets, target{path: path, isDir: isDir})
	}

	sort.Slice(targets, func(i, j int) bool { return len(targets[i].path) < len(targets[j].path) })
	kept := targets[:0]
	for _, candidate := range targets {
		covered := false
		for _, parent := range kept {
			if parent.isDir && pathInside(parent.path, candidate.path) {
				covered = true
				break
			}
		}
		if covered {
			skipped++
			continue
		}
		kept = append(kept, candidate)
	}
	for _, target := range kept {
		if target.isDir {
			dirs = append(dirs, dirTask{path: target.path, remove: !keepRoot})
		} else {
			files = append(files, target.path)
		}
	}
	return dirs, files, skipped, errs
}

func pathInside(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil || rel == "." || rel == ".." {
		return rel == "."
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func run(args []string, stdout, stderr io.Writer) int {
	workers := defaultWorkers()
	scanWorkers := 0
	var keepRoot, dryRun, quiet, force, showVersion bool
	var retries int

	flags := flag.NewFlagSet(commandName, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.IntVar(&workers, "j", workers, "文件删除并发数")
	flags.IntVar(&workers, "workers", workers, "文件删除并发数")
	flags.IntVar(&scanWorkers, "s", 0, "目录扫描并发数（默认 min(j, 8)）")
	flags.IntVar(&scanWorkers, "scan-workers", 0, "目录扫描并发数（默认 min(j, 8)）")
	flags.BoolVar(&keepRoot, "k", false, "保留传入的顶层目录")
	flags.BoolVar(&keepRoot, "keep-root", false, "保留传入的顶层目录")
	flags.BoolVar(&dryRun, "n", false, "只扫描并统计，不删除")
	flags.BoolVar(&dryRun, "dry-run", false, "只扫描并统计，不删除")
	flags.BoolVar(&force, "f", false, "遇到只读文件时尝试清除只读属性")
	flags.BoolVar(&force, "force", false, "遇到只读文件时尝试清除只读属性")
	flags.IntVar(&retries, "retries", 0, "删除失败后的重试次数")
	flags.BoolVar(&quiet, "q", false, "成功时不输出")
	flags.BoolVar(&quiet, "quiet", false, "成功时不输出")
	flags.BoolVar(&showVersion, "version", false, "显示版本")
	flags.Usage = func() {
		fmt.Fprintf(stderr, "用法: %s [选项] <文件或目录> [...]\n", flags.Name())
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if showVersion {
		fmt.Fprintln(stdout, "Fast Delete", version)
		return 0
	}
	if flags.NArg() == 0 {
		flags.Usage()
		return 2
	}
	if workers < 1 || scanWorkers < 0 || retries < 0 {
		fmt.Fprintln(stderr, "并发数必须大于 0，重试次数不能为负数")
		return 2
	}
	if scanWorkers == 0 {
		scanWorkers = workers
		if scanWorkers > 8 {
			scanWorkers = 8
		}
	}

	start := time.Now()
	result := removePaths(flags.Args(), options{
		workers: workers, scanWorkers: scanWorkers, keepRoot: keepRoot,
		dryRun: dryRun, force: force, retries: retries,
	})
	if result.Errors > 0 {
		for _, err := range result.Samples {
			fmt.Fprintln(stderr, "错误:", err)
		}
		if remaining := int(result.Errors) - len(result.Samples); remaining > 0 {
			fmt.Fprintf(stderr, "另有 %d 个错误未显示\n", remaining)
		}
	}
	if !quiet || result.Errors > 0 {
		verb := "已删除"
		if dryRun {
			verb = "将删除"
		}
		fmt.Fprintf(stdout, "%s %d 个文件、%d 个目录，用时 %s", verb, result.Files, result.Dirs, time.Since(start).Round(time.Millisecond))
		if result.Skipped > 0 {
			fmt.Fprintf(stdout, "（跳过 %d 个重复/嵌套目标）", result.Skipped)
		}
		fmt.Fprintln(stdout)
	}
	if result.Errors > 0 {
		return 1
	}
	return 0
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
