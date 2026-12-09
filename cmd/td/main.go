package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

func main() {
	root := flag.String("root", "testdata", "Directory for generated test data")
	dirs := flag.Int("dirs", 100, "Number of directories")
	files := flag.Int("files", 1000, "Number of files per directory")
	workers := flag.Int("j", 8, "Number of file creation workers")
	flag.Parse()
	if *dirs < 1 || *files < 0 || *workers < 1 {
		fmt.Fprintln(os.Stderr, "Directory and worker counts must be positive. Files per directory must be zero or greater.")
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
