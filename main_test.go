package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func makeTree(t *testing.T, root string, dirs, filesPerDir int) {
	t.Helper()
	for i := 0; i < dirs; i++ {
		dir := filepath.Join(root, fmt.Sprintf("d%03d", i), "nested")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for j := 0; j < filesPerDir; j++ {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%03d", j)), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestRemovePaths(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "remove-me")
	makeTree(t, root, 12, 20)

	got := removePaths([]string{root}, options{workers: 8, scanWorkers: 4})
	if got.Errors != 0 {
		t.Fatalf("unexpected errors: %v", got.Samples)
	}
	if got.Files != 240 || got.Dirs != 25 {
		t.Fatalf("got files=%d dirs=%d, want 240 and 25", got.Files, got.Dirs)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("root still exists: %v", err)
	}
}

func TestKeepRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "keep-me")
	makeTree(t, root, 3, 4)

	got := removePaths([]string{root}, options{workers: 4, scanWorkers: 2, keepRoot: true})
	if got.Errors != 0 {
		t.Fatalf("unexpected errors: %v", got.Samples)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("root should be an empty directory: entries=%d err=%v", len(entries), err)
	}
}

func TestDryRun(t *testing.T) {
	root := filepath.Join(t.TempDir(), "preview")
	makeTree(t, root, 2, 3)
	got := removePaths([]string{root}, options{workers: 3, scanWorkers: 2, dryRun: true})
	if got.Files != 6 || got.Dirs != 5 || got.Errors != 0 {
		t.Fatalf("unexpected result: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(root, "d000", "nested", "f000")); err != nil {
		t.Fatalf("dry-run modified tree: %v", err)
	}
}

func TestDuplicateAndNestedTargets(t *testing.T) {
	root := filepath.Join(t.TempDir(), "tree")
	makeTree(t, root, 1, 1)
	nested := filepath.Join(root, "d000")
	got := removePaths([]string{nested, root, root}, options{workers: 2, scanWorkers: 2})
	if got.Errors != 0 || got.Skipped != 2 {
		t.Fatalf("unexpected result: %+v", got)
	}
}

func TestFilesAndEmptyDirectory(t *testing.T) {
	parent := t.TempDir()
	file := filepath.Join(parent, "file")
	empty := filepath.Join(parent, "empty")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	got := removePaths([]string{file, empty}, options{workers: 2, scanWorkers: 2})
	if got.Errors != 0 || got.Files != 1 || got.Dirs != 1 {
		t.Fatalf("unexpected result: %+v", got)
	}
}

func TestRefusesFilesystemRoot(t *testing.T) {
	volume := filepath.VolumeName(t.TempDir()) + string(filepath.Separator)
	got := removePaths([]string{volume}, options{workers: 1, scanWorkers: 1, dryRun: true})
	if got.Errors != 1 {
		t.Fatalf("got %d errors, want 1", got.Errors)
	}
}

func TestDoesNotFollowDirectorySymlink(t *testing.T) {
	parent := t.TempDir()
	target := filepath.Join(parent, "target")
	root := filepath.Join(parent, "root")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "must-survive"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, "link")); err != nil {
		t.Skipf("directory symlinks unavailable: %v", err)
	}
	got := removePaths([]string{root}, options{workers: 2, scanWorkers: 2})
	if got.Errors != 0 {
		t.Fatalf("unexpected errors: %v", got.Samples)
	}
	if _, err := os.Stat(filepath.Join(target, "must-survive")); err != nil {
		t.Fatalf("followed directory symlink: %v", err)
	}
}

func TestLongPath(t *testing.T) {
	root := filepath.Join(t.TempDir(), "long")
	dir := root
	for i := 0; i < 8; i++ {
		dir = filepath.Join(dir, fmt.Sprintf("segment-%02d-%s", i, "abcdefghijklmnopqrstuvwxyz"))
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Skipf("long paths unavailable: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "file"), nil, 0o644); err != nil {
		t.Skipf("long paths unavailable: %v", err)
	}
	got := removePaths([]string{root}, options{workers: 4, scanWorkers: 2})
	if got.Errors != 0 {
		t.Fatalf("unexpected long-path errors: %v", got.Samples)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("long-path root still exists: %v", err)
	}
}

func TestRunValidation(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-j", "0", "somewhere"}, &stdout, &stderr); code != 2 {
		t.Fatalf("got exit code %d, want 2", code)
	}
}

func BenchmarkRemoveFlat1000(b *testing.B) {
	b.StopTimer()
	for i := 0; i < b.N; i++ {
		root := filepath.Join(b.TempDir(), fmt.Sprintf("tree-%d", i))
		if err := os.Mkdir(root, 0o755); err != nil {
			b.Fatal(err)
		}
		for j := 0; j < 1000; j++ {
			if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("%06d", j)), nil, 0o644); err != nil {
				b.Fatal(err)
			}
		}
		b.StartTimer()
		got := removePaths([]string{root}, options{workers: 16, scanWorkers: 4})
		b.StopTimer()
		if got.Errors != 0 {
			b.Fatal(got.Samples)
		}
	}
}

func BenchmarkWorkersFlat1000(b *testing.B) {
	for _, workers := range []int{1, 4, 8, 16, 32} {
		b.Run(fmt.Sprintf("j%d", workers), func(b *testing.B) {
			b.StopTimer()
			for i := 0; i < b.N; i++ {
				root := filepath.Join(b.TempDir(), fmt.Sprintf("tree-%d", i))
				if err := os.Mkdir(root, 0o755); err != nil {
					b.Fatal(err)
				}
				for j := 0; j < 1000; j++ {
					if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("%06d", j)), nil, 0o644); err != nil {
						b.Fatal(err)
					}
				}
				b.StartTimer()
				got := removePaths([]string{root}, options{workers: workers, scanWorkers: 1})
				b.StopTimer()
				if got.Errors != 0 {
					b.Fatal(got.Samples)
				}
			}
		})
	}
}

func BenchmarkRemoveAllFlat1000(b *testing.B) {
	b.StopTimer()
	for i := 0; i < b.N; i++ {
		root := filepath.Join(b.TempDir(), fmt.Sprintf("tree-%d", i))
		if err := os.Mkdir(root, 0o755); err != nil {
			b.Fatal(err)
		}
		for j := 0; j < 1000; j++ {
			if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("%06d", j)), nil, 0o644); err != nil {
				b.Fatal(err)
			}
		}
		b.StartTimer()
		if err := os.RemoveAll(root); err != nil {
			b.Fatal(err)
		}
		b.StopTimer()
	}
}
