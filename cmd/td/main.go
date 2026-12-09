package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

func main() {
	root := flag.String("root", "testdata", "测试数据目录")
	dirs := flag.Int("dirs", 100, "目录数")
	files := flag.Int("files", 1000, "每个目录的文件数")
	workers := flag.Int("j", 8, "创建并发数")
	flag.Parse()
	if *dirs < 1 || *files < 0 || *workers < 1 {
		fmt.Fprintln(os.Stderr, "参数必须为正数")
		os.Exit(2)
	}
	if err := os.MkdirAll(*root, 0o755); err != nil {
		panic(err)
	}
	jobs := make(chan string, *workers*16)
	var wg sync.WaitGroup
	wg.Add(*workers)
	for i := 0; i < *workers; i++ {
		go func() {
			defer wg.Done()
			for path := range jobs {
				file, err := os.Create(path)
				if err != nil {
					panic(err)
				}
				file.Close()
			}
		}()
	}
	for i := 0; i < *dirs; i++ {
		dir := filepath.Join(*root, fmt.Sprintf("d%05d", i))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			panic(err)
		}
		for j := 0; j < *files; j++ {
			jobs <- filepath.Join(dir, fmt.Sprintf("f%07d", j))
		}
	}
	close(jobs)
	wg.Wait()
}
