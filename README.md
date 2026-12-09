# Fast Delete

**A concurrent file and directory deletion tool with a Go CLI and a Windows desktop interface.**

Fast Delete is built for caches, build artifacts, and other directories full of small files. It queues files for deletion as it scans the directory tree. Once the file workers finish, it removes directories from the deepest level up. On Windows, you can drag files and folders into the app, adjust the worker count, and review your selection before confirming deletion.

![Fast Delete for Windows with three example paths in the target list](screenshots/windows-gui-en.png)

## How it works

```mermaid
flowchart LR
    A["Validate and deduplicate targets"] --> B["Scan directories concurrently"]
    B -->|Files| C["Queue files for deletion"]
    B -->|Directories| D["Group directories by depth"]
    C --> E["Wait for the file workers"]
    D --> E
    E --> F["Remove directories from deepest to shallowest"]
```

Scanning and file deletion use separate worker pools, so file deletion can start as soon as a scanner finds a file. In the directory phase, workers finish each level before moving up to its parent level. The Go engine uses only the standard library.

Performance depends on the drive, directory layout, and real-time scanning. Use equivalent test directory trees when comparing worker counts.

## Build from source

Fast Delete requires Go 1.20 or later. To build the Windows desktop app, you also need the .NET Framework C# compiler. Run these commands in PowerShell from the repository root.

```powershell
go build -trimpath -ldflags "-s -w" -o fast-delete.exe .
.\build-gui.ps1
```

Keep `fast-delete.exe` and `fast-delete-gui.exe` in the same folder. Open the GUI, add your targets, and review the list and options before confirming. Deleted items bypass the Recycle Bin.

To build the Linux CLI, run this command from the repository root.

```sh
go build -trimpath -ldflags "-s -w" -o fast-delete .
```

## Command-line usage

This PowerShell example creates a test directory and runs a preview of what Fast Delete would remove.

```powershell
$demo = Join-Path ([IO.Path]::GetTempPath()) ("fast-delete-demo-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $demo | Out-Null
Set-Content -LiteralPath (Join-Path $demo "sample.txt") -Value "demo"
.\fast-delete.exe -n $demo
```

| Option | Description |
| --- | --- |
| `-n` / `-dry-run` | Preview the number of files and directories that would be removed. |
| `-k` / `-keep-root` | Remove directory contents while keeping the specified top-level directories. |
| `-j N` / `-workers N` | Set the number of file deletion workers. The default is twice the logical CPU count, limited to 8–32. |
| `-s N` / `-scan-workers N` | Set the number of directory scanners. The default is the smaller of 8 and the deletion worker count. |
| `-f` / `-force` | If deletion fails, try to adjust permissions or clear the read-only attribute. |
| `-retries N` | Set the number of retries after a deletion failure. |
| `-q` / `-quiet` | Suppress the summary on success. |
| `-version` | Show the Fast Delete version. |

The CLI accepts multiple paths and rejects file system roots. Exit code `0` means success, `1` means a scan or deletion failed, and `2` means an argument error.

## Tests and benchmarks

```powershell
go test ./...
go vet ./...
go test -run '^$' -bench . -benchmem
```

`cmd/td` generates directory trees for testing. `cmd/tc` runs a command and reports how long it took. Generate a fresh tree in a temporary directory for each run to compare the same workload at different worker counts.

## Credits and license

Based on KM911's multithreaded deletion tool. The original [MIT license](LICENSE) is included. [Upstream repository](https://github.com/KM911/fr)
