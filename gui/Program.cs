using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.IO;
using System.Text;
using System.Threading;
using System.Windows.Forms;

namespace FastDeleteGui
{
    internal static class Program
    {
        [STAThread]
        private static void Main()
        {
            Application.EnableVisualStyles();
            Application.SetCompatibleTextRenderingDefault(false);
            Application.Run(new MainForm());
        }
    }

    internal sealed class MainForm : Form
    {
        private readonly ListBox targets = new ListBox();
        private readonly Button addFiles = new Button();
        private readonly Button addFolder = new Button();
        private readonly Button removeSelected = new Button();
        private readonly Button clear = new Button();
        private readonly Button delete = new Button();
        private readonly NumericUpDown workers = new NumericUpDown();
        private readonly NumericUpDown retries = new NumericUpDown();
        private readonly CheckBox keepRoot = new CheckBox();
        private readonly CheckBox force = new CheckBox();
        private readonly Label status = new Label();
        private bool running;

        internal MainForm()
        {
            Text = "Fast Delete";
            StartPosition = FormStartPosition.CenterScreen;
            MinimumSize = new Size(680, 430);
            ClientSize = new Size(760, 500);
            Font = new Font("Microsoft YaHei UI", 9F);
            AllowDrop = true;

            var hint = new Label
            {
                AutoSize = true,
                Text = "把文件或文件夹拖到这里，或使用下方按钮添加。删除不会经过回收站。",
                ForeColor = Color.FromArgb(90, 90, 90),
                Location = new Point(14, 14)
            };

            targets.Anchor = AnchorStyles.Top | AnchorStyles.Bottom | AnchorStyles.Left | AnchorStyles.Right;
            targets.HorizontalScrollbar = true;
            targets.IntegralHeight = false;
            targets.SelectionMode = SelectionMode.MultiExtended;
            targets.Location = new Point(14, 42);
            targets.Size = new Size(732, 300);

            addFiles.Text = "添加文件…";
            addFiles.Location = new Point(14, 354);
            addFiles.Size = new Size(92, 30);
            addFiles.Click += AddFilesClicked;

            addFolder.Text = "添加文件夹…";
            addFolder.Location = new Point(112, 354);
            addFolder.Size = new Size(104, 30);
            addFolder.Click += AddFolderClicked;

            removeSelected.Text = "移除选中";
            removeSelected.Location = new Point(222, 354);
            removeSelected.Size = new Size(92, 30);
            removeSelected.Click += delegate { RemoveSelectedTargets(); };

            clear.Text = "清空列表";
            clear.Location = new Point(320, 354);
            clear.Size = new Size(92, 30);
            clear.Click += delegate { targets.Items.Clear(); UpdateStatus(); };

            var workersLabel = new Label
            {
                AutoSize = true,
                Text = "删除并发：",
                Location = new Point(14, 406)
            };
            workers.Minimum = 1;
            workers.Maximum = 256;
            workers.Value = DefaultWorkers();
            workers.Location = new Point(88, 402);
            workers.Size = new Size(62, 25);

            var retriesLabel = new Label
            {
                AutoSize = true,
                Text = "失败重试：",
                Location = new Point(166, 406)
            };
            retries.Minimum = 0;
            retries.Maximum = 10;
            retries.Value = 0;
            retries.Location = new Point(240, 402);
            retries.Size = new Size(54, 25);

            keepRoot.AutoSize = true;
            keepRoot.Text = "保留顶层文件夹";
            keepRoot.Location = new Point(316, 404);

            force.AutoSize = true;
            force.Text = "处理只读文件";
            force.Location = new Point(446, 404);

            status.Anchor = AnchorStyles.Bottom | AnchorStyles.Left | AnchorStyles.Right;
            status.AutoEllipsis = true;
            status.ForeColor = Color.FromArgb(90, 90, 90);
            status.Location = new Point(14, 460);
            status.Size = new Size(560, 25);
            status.TextAlign = ContentAlignment.MiddleLeft;

            delete.Anchor = AnchorStyles.Bottom | AnchorStyles.Right;
            delete.Text = "永久删除";
            delete.BackColor = Color.FromArgb(190, 45, 45);
            delete.ForeColor = Color.White;
            delete.FlatStyle = FlatStyle.Flat;
            delete.FlatAppearance.BorderSize = 0;
            delete.Location = new Point(626, 448);
            delete.Size = new Size(120, 38);
            delete.Click += DeleteClicked;

            Controls.AddRange(new Control[] {
                hint, targets, addFiles, addFolder, removeSelected, clear,
                workersLabel, workers, retriesLabel, retries, keepRoot, force,
                status, delete
            });

            DragEnter += DragEntered;
            DragDrop += FilesDropped;
            targets.KeyDown += TargetsKeyDown;
            Resize += delegate { LayoutLowerControls(); };
            LayoutLowerControls();
            UpdateStatus();
        }

        private static decimal DefaultWorkers()
        {
            int count = Environment.ProcessorCount * 2;
            if (count < 8) count = 8;
            if (count > 32) count = 32;
            return count;
        }

        private void LayoutLowerControls()
        {
            int listBottom = ClientSize.Height - 158;
            if (listBottom < 210) listBottom = 210;
            targets.Height = listBottom - targets.Top;
            int buttonsTop = listBottom + 12;
            addFiles.Top = buttonsTop;
            addFolder.Top = buttonsTop;
            removeSelected.Top = buttonsTop;
            clear.Top = buttonsTop;

            int optionsTop = buttonsTop + 50;
            foreach (Control control in Controls)
            {
                if (control is NumericUpDown || control == keepRoot || control == force)
                    control.Top = optionsTop - 2;
            }
            foreach (Control control in Controls)
            {
                if (control is Label && control != status && control.Top > 350)
                    control.Top = optionsTop + 2;
            }
        }

        private void AddFilesClicked(object sender, EventArgs e)
        {
            using (var dialog = new OpenFileDialog())
            {
                dialog.Multiselect = true;
                dialog.Title = "选择要永久删除的文件";
                if (dialog.ShowDialog(this) == DialogResult.OK)
                    AddTargets(dialog.FileNames);
            }
        }

        private void AddFolderClicked(object sender, EventArgs e)
        {
            using (var dialog = new FolderBrowserDialog())
            {
                dialog.Description = "选择要永久删除的文件夹";
                dialog.ShowNewFolderButton = false;
                if (dialog.ShowDialog(this) == DialogResult.OK)
                    AddTargets(new[] { dialog.SelectedPath });
            }
        }

        private void DragEntered(object sender, DragEventArgs e)
        {
            e.Effect = !running && e.Data.GetDataPresent(DataFormats.FileDrop)
                ? DragDropEffects.Copy : DragDropEffects.None;
        }

        private void FilesDropped(object sender, DragEventArgs e)
        {
            var paths = e.Data.GetData(DataFormats.FileDrop) as string[];
            if (paths != null) AddTargets(paths);
        }

        private void TargetsKeyDown(object sender, KeyEventArgs e)
        {
            if (e.KeyCode == Keys.Delete && !running)
            {
                RemoveSelectedTargets();
                e.Handled = true;
            }
        }

        private void AddTargets(IEnumerable<string> paths)
        {
            var existing = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
            foreach (object item in targets.Items) existing.Add((string)item);
            foreach (string input in paths)
            {
                string path;
                try { path = Path.GetFullPath(input); }
                catch { continue; }
                if (existing.Add(path)) targets.Items.Add(path);
            }
            UpdateStatus();
        }

        private void RemoveSelectedTargets()
        {
            while (targets.SelectedIndices.Count > 0)
                targets.Items.RemoveAt(targets.SelectedIndices[0]);
            UpdateStatus();
        }

        private void UpdateStatus()
        {
            if (!running) status.Text = "已选择 " + targets.Items.Count + " 个目标";
        }

        private void DeleteClicked(object sender, EventArgs e)
        {
            if (running) return;
            if (targets.Items.Count == 0)
            {
                MessageBox.Show(this, "请先添加要删除的文件或文件夹。", "没有目标",
                    MessageBoxButtons.OK, MessageBoxIcon.Information);
                return;
            }

            string message = "将永久删除列表中的 " + targets.Items.Count +
                " 个目标及其内容。\n\n此操作不经过回收站，无法撤销。是否继续？";
            if (MessageBox.Show(this, message, "确认永久删除",
                MessageBoxButtons.YesNo, MessageBoxIcon.Warning,
                MessageBoxDefaultButton.Button2) != DialogResult.Yes) return;

            var paths = new List<string>();
            foreach (object item in targets.Items) paths.Add((string)item);
            int workerCount = Decimal.ToInt32(workers.Value);
            int retryCount = Decimal.ToInt32(retries.Value);
            bool shouldKeepRoot = keepRoot.Checked;
            bool shouldForce = force.Checked;

            SetRunning(true);
            ThreadPool.QueueUserWorkItem(delegate
            {
                RunDelete(paths, workerCount, retryCount, shouldKeepRoot, shouldForce);
            });
        }

        private void RunDelete(List<string> paths, int workerCount, int retryCount,
            bool shouldKeepRoot, bool shouldForce)
        {
            string output = "";
            string error = "";
            int exitCode = -1;
            try
            {
                string engine = Path.Combine(AppDomain.CurrentDomain.BaseDirectory, "fast-delete.exe");
                if (!File.Exists(engine))
                    throw new FileNotFoundException("找不到删除核心，请把 fast-delete.exe 与 fast-delete-gui.exe 放在同一文件夹。", engine);

                var arguments = new List<string> { "-j", workerCount.ToString(), "-q" };
                if (retryCount > 0) { arguments.Add("-retries"); arguments.Add(retryCount.ToString()); }
                if (shouldKeepRoot) arguments.Add("-k");
                if (shouldForce) arguments.Add("-f");
                arguments.AddRange(paths);

                var start = new ProcessStartInfo
                {
                    FileName = engine,
                    Arguments = JoinArguments(arguments),
                    UseShellExecute = false,
                    CreateNoWindow = true,
                    RedirectStandardOutput = true,
                    RedirectStandardError = true,
                    WorkingDirectory = AppDomain.CurrentDomain.BaseDirectory
                };
                using (var process = Process.Start(start))
                {
                    output = process.StandardOutput.ReadToEnd();
                    error = process.StandardError.ReadToEnd();
                    process.WaitForExit();
                    exitCode = process.ExitCode;
                }
            }
            catch (Exception ex)
            {
                error = ex.Message;
            }

            BeginInvoke((MethodInvoker)delegate
            {
                SetRunning(false);
                if (exitCode == 0)
                {
                    targets.Items.Clear();
                    status.Text = "删除完成";
                    MessageBox.Show(this, "删除完成。", "Fast Delete",
                        MessageBoxButtons.OK, MessageBoxIcon.Information);
                }
                else
                {
                    string details = string.IsNullOrWhiteSpace(error) ? output : error;
                    if (details.Length > 3000) details = details.Substring(0, 3000) + "\n…";
                    status.Text = "删除未完全成功";
                    MessageBox.Show(this, "部分目标删除失败：\n\n" + details.Trim(),
                        "删除失败", MessageBoxButtons.OK, MessageBoxIcon.Error);
                }
            });
        }

        private void SetRunning(bool value)
        {
            running = value;
            addFiles.Enabled = !value;
            addFolder.Enabled = !value;
            removeSelected.Enabled = !value;
            clear.Enabled = !value;
            delete.Enabled = !value;
            workers.Enabled = !value;
            retries.Enabled = !value;
            keepRoot.Enabled = !value;
            force.Enabled = !value;
            AllowDrop = !value;
            status.Text = value ? "正在高速删除，请稍候…" : "已选择 " + targets.Items.Count + " 个目标";
        }

        private static string JoinArguments(IEnumerable<string> arguments)
        {
            var result = new StringBuilder();
            foreach (string argument in arguments)
            {
                if (result.Length > 0) result.Append(' ');
                result.Append(QuoteArgument(argument));
            }
            return result.ToString();
        }

        // Implements the Windows CommandLineToArgvW quoting rules.
        private static string QuoteArgument(string value)
        {
            if (value.Length > 0 && value.IndexOfAny(new[] { ' ', '\t', '\n', '\v', '"' }) < 0)
                return value;

            var result = new StringBuilder("\"");
            int backslashes = 0;
            foreach (char ch in value)
            {
                if (ch == '\\')
                {
                    backslashes++;
                }
                else if (ch == '"')
                {
                    result.Append('\\', backslashes * 2 + 1);
                    result.Append('"');
                    backslashes = 0;
                }
                else
                {
                    result.Append('\\', backslashes);
                    result.Append(ch);
                    backslashes = 0;
                }
            }
            result.Append('\\', backslashes * 2);
            result.Append('"');
            return result.ToString();
        }
    }
}
