# Fast Delete

**面向大量文件与目录的并发删除工具，提供 Go 命令行和 Windows 图形界面。**

Fast Delete 面向缓存、构建产物和其他含大量小文件的目录。程序在扫描目录的同时分发文件删除任务，最后从最深一层开始清理目录。Windows 界面支持拖放多个目标、调整并发数和删除前确认。

*Concurrent file and directory deletion with a Go CLI and a Windows drag-and-drop interface.*

![Fast Delete 的 Windows 界面，列表中有三个示例路径](screenshots/windows-gui.png)

截图中的路径用于演示界面。

## 删除流程

```mermaid
flowchart LR
    A["校验目标、合并重复与嵌套路径"] --> B["并发扫描目录"]
    B -->|发现文件| C["分发给删除任务"]
    B -->|记录目录深度| D["按层整理目录"]
    C --> E["等待文件阶段结束"]
    D --> E
    E --> F["从最深一层开始删除目录"]
```

目录扫描和文件删除分别调度，所以扫描到的文件可以立即进入删除队列。目录阶段在文件阶段结束后开始，每一层均完成后才继续处理父层。Go 核心仅使用标准库。

实际耗时受磁盘、目录结构和实时扫描影响。可以用同一批临时测试数据比较不同并发数。

## 构建

需要 Go 1.20 或更新版本。Windows 图形界面还需要 .NET Framework 的 C# 编译器。在仓库根目录打开 PowerShell 并运行以下命令。

```powershell
go build -trimpath -ldflags "-s -w" -o fast-delete.exe .
.\build-gui.ps1
```

将生成的 `fast-delete.exe` 和 `fast-delete-gui.exe` 放在同一目录。打开图形程序，拖入目标，检查列表和选项，再在确认窗口中决定是否执行。实际删除会跳过回收站。

Linux 命令行版本可以在仓库根目录运行以下命令构建。

```sh
go build -trimpath -ldflags "-s -w" -o fast-delete .
```

## 命令行用法

可以先预览一个自己创建的测试目录。下面的 PowerShell 示例只扫描并统计。

```powershell
$demo = Join-Path ([IO.Path]::GetTempPath()) ("fast-delete-demo-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $demo | Out-Null
Set-Content -LiteralPath (Join-Path $demo "sample.txt") -Value "demo"
.\fast-delete.exe -n $demo
```

| 参数 | 用途 |
| --- | --- |
| `-n` / `-dry-run` | 预览将处理的文件和目录数量 |
| `-k` / `-keep-root` | 清空目录内容并保留传入的顶层目录 |
| `-j N` / `-workers N` | 设置文件删除并发数，默认按 CPU 线程数限制在 8–32 |
| `-s N` / `-scan-workers N` | 设置目录扫描并发数，默认取删除并发数和 8 中较小的值 |
| `-f` / `-force` | 删除失败时尝试调整权限或清除只读属性 |
| `-retries N` | 设置失败后重试次数 |
| `-q` / `-quiet` | 仅在遇到错误时输出 |
| `-version` | 显示 Fast Delete 版本 |

CLI 支持一次传入多个路径。程序会拒绝文件系统根目录。退出码 `0` 表示成功，`1` 表示有删除或扫描错误，`2` 表示参数错误。

## 测试与调优

```powershell
go test ./...
go vet ./...
go test -run '^$' -bench . -benchmem
```

`cmd/td` 生成测试目录树，`cmd/tc` 计时并运行指定命令。给生成器指定一个新的临时目录，即可在不同并发设置下重复比较同样规模的数据。

## 项目来源

基于 KM911 的多线程删除工具整理，并保留原始 [MIT 许可证](LICENSE)。 [原项目仓库](https://github.com/KM911/fr)
