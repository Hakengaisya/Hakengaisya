using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.IO;
using System.IO.Compression;
using System.Net;
using System.Net.Sockets;
using System.Reflection;
using System.Threading.Tasks;
using System.Windows.Forms;
using System.Web.Script.Serialization;

[assembly: AssemblyTitle("Hakengaisya Setup")]
[assembly: AssemblyProduct("Hakengaisya")]
[assembly: AssemblyVersion("0.8.8.0")]

internal sealed class Setup : Form
{
    static readonly string[] Clients = { "codex", "claude", "agy", "omp", "cursor" };
    static readonly string[] Names = { "Codex", "Claude Code", "Antigravity", "OMP", "Cursor" };
    static readonly string BaseDir = Path.Combine(Environment.GetEnvironmentVariable("LOCALAPPDATA"), "Programs", "Hakengaisya");
    static readonly string Launcher = Path.Combine(BaseDir, "hakengaisya-room.exe");
    static readonly Color Canvas = Color.FromArgb(23, 24, 30);
    static readonly Color Surface = Color.FromArgb(34, 35, 43);
    static readonly Color Accent = Color.FromArgb(178, 166, 255);
    static readonly Color Secondary = Color.FromArgb(188, 189, 206);
    readonly CheckBox[] select = new CheckBox[Clients.Length];
    readonly TextBox[] keys = new TextBox[Clients.Length];
    readonly Button submit;
    readonly Button cancel;
    readonly Label status;
    readonly Label heading;
    readonly Label intro;
    readonly Label keyHeader;
    bool running, done;
    string installedBuild;
    string[] installWarnings;

    enum HubState { Stopped, Current, Previous, Unavailable }

    static HubState Identify(string json, string selected)
    {
        var data = new JavaScriptSerializer().Deserialize<Dictionary<string, object>>(json);
        object service, health, id;
        if (data == null || !data.TryGetValue("service", out service) ||
            (service as string) != "hakengaisya-room" || !data.TryGetValue("status", out health) ||
            (health as string) != "ok") return HubState.Unavailable;
        if (String.IsNullOrEmpty(selected) || selected.Length != 64) return HubState.Unavailable;
        return data.TryGetValue("build_id", out id) && selected == id as string ? HubState.Current : HubState.Previous;
    }

    static HubState InspectHub(string selected)
    {
        try
        {
            var req = (HttpWebRequest)WebRequest.Create("http://127.0.0.1:47292/healthz");
            req.Proxy = null;
            req.Timeout = req.ReadWriteTimeout = 1400;
            req.AllowAutoRedirect = false;
            req.KeepAlive = false;
            using (var response = (HttpWebResponse)req.GetResponse())
            using (var reader = new StreamReader(response.GetResponseStream()))
            {
                char[] body = new char[8192];
                int n = reader.ReadBlock(body, 0, body.Length);
                if (response.StatusCode != HttpStatusCode.OK || n == body.Length) return HubState.Unavailable;
                return Identify(new string(body, 0, n), selected);
            }
        }
        catch (WebException ex)
        {
            var socket = ex.GetBaseException() as SocketException;
            if (socket != null && socket.SocketErrorCode == SocketError.ConnectionRefused) return HubState.Stopped;
            return HubState.Unavailable;
        }
        catch (Exception) { return HubState.Unavailable; }
    }

    void ShowHubState(HubState state)
    {
        bool blocked = state != HubState.Current;
        heading.Text = state == HubState.Previous ? "Restart the running Hub" :
            blocked ? "Check the local Hub" : "Your workspace is ready";
        intro.Text = state == HubState.Previous
            ? "Another build is serving this workspace. Close that Hub and run setup again."
            : blocked
                ? "Setup cannot verify the new Hub on port 47292. Check again when it is ready or retry setup."
                : "The new Hub is running. Open Hakengaisya in a fresh tab. Reload other tabs after saving drafts.";
        status.Text = "Installed build " + installedBuild.Substring(0, 10) + (blocked ? " · Not active" : "");
        submit.Text = blocked ? "Check again" : "Open Hakengaisya";
        cancel.Text = "Close";
    }

    async void CheckAndOpen()
    {
        if (running) return;
        running = true;
        submit.Enabled = cancel.Enabled = false;
        try
        {
            HubState state = await Task.Run(() => InspectHub(installedBuild));
            ShowHubState(state);
            if (state != HubState.Current) return;
            Process.Start(new ProcessStartInfo(Launcher, "serve --addr 127.0.0.1:47292 --open") {
                UseShellExecute = false, CreateNoWindow = true, WorkingDirectory = BaseDir
            });
            running = false;
            Close();
        }
        catch (Exception err) { MessageBox.Show(this, err.Message, Text, MessageBoxButtons.OK, MessageBoxIcon.Error); }
        finally
        {
            running = false;
            if (!IsDisposed) submit.Enabled = cancel.Enabled = true;
        }
    }

    static void Unpack(string folder)
    {
        Directory.CreateDirectory(Path.Combine(folder, "runtime"));
        string[] files = { "hakengaisya.exe", @"runtime\node.exe", @"runtime\LICENSE" };
        for (int i = 0; i < files.Length; ++i)
        {
            using (var resource = Assembly.GetExecutingAssembly().GetManifestResourceStream("bundle" + i))
            using (var compressed = new GZipStream(resource, CompressionMode.Decompress))
            using (var target = File.Open(Path.Combine(folder, files[i]), FileMode.CreateNew, FileAccess.Write))
                compressed.CopyTo(target);
        }
    }

    static string Run(string program, string args, string input)
    {
        var info = new ProcessStartInfo(program, args) {
            UseShellExecute = false, CreateNoWindow = true, RedirectStandardError = true,
            RedirectStandardInput = true, RedirectStandardOutput = true,
            StandardOutputEncoding = System.Text.Encoding.UTF8,
            WorkingDirectory = Path.GetDirectoryName(program)
        };
        using (var proc = Process.Start(info))
        {
            if (input != null) proc.StandardInput.WriteLine(input);
            proc.StandardInput.Close();
            var error = proc.StandardError.ReadToEndAsync();
            string output = proc.StandardOutput.ReadToEnd();
            proc.WaitForExit();
            if (proc.ExitCode != 0) throw new InvalidOperationException(error.Result.Trim());
            return output;
        }
    }

    sealed class InstallReport
    {
        public string[] warnings { get; set; }
    }

    static string[] ReadWarnings(string output)
    {
        var report = new JavaScriptSerializer().Deserialize<InstallReport>(output);
        return report == null ? null : report.warnings;
    }

    static string[] Install(string choices, string[] invitations)
    {
        string stage = Path.Combine(BaseDir, ".setup-" + Guid.NewGuid().ToString("N"));
        try
        {
            Unpack(stage);
            var pairs = new Dictionary<string, string>();
            for (int i = 0; i < Clients.Length; ++i)
                if (!String.IsNullOrWhiteSpace(invitations[i])) pairs[Clients[i]] = invitations[i];
            string output = Run(Path.Combine(stage, "hakengaisya.exe"), "install --clients " + choices + " --pair-stdin --activate-hub",
                new JavaScriptSerializer().Serialize(pairs));
            return ReadWarnings(output);
        }
        finally
        {
            if (Directory.Exists(stage)) Directory.Delete(stage, true);
        }
    }

    Label TextAt(string caption, int left, int top, int width, int height, float size, bool bold, Color color)
    {
        var label = new Label { Text = caption, Bounds = new Rectangle(left, top, width, height),
            ForeColor = color, Font = new Font("Segoe UI", size, bold ? FontStyle.Bold : FontStyle.Regular),
            AutoEllipsis = true, UseMnemonic = false };
        Controls.Add(label);
        return label;
    }

    Button ActionButton(string label, int x, int width, bool primary)
    {
        var b = new Button { Text = label, Bounds = new Rectangle(x, 552, width, 42),
            BackColor = primary ? Accent : Surface, ForeColor = primary ? Canvas : Color.White,
            Font = new Font("Segoe UI", 10, FontStyle.Bold), FlatStyle = FlatStyle.Flat, Cursor = Cursors.Hand };
        b.FlatAppearance.BorderSize = 0;
        Controls.Add(b);
        return b;
    }

    Setup()
    {
        Text = "Hakengaisya Setup";
        StartPosition = FormStartPosition.CenterScreen;
        FormBorderStyle = FormBorderStyle.FixedSingle;
        MaximizeBox = false;
        AutoScaleDimensions = new SizeF(96, 96);
        AutoScaleMode = AutoScaleMode.Dpi;
        ClientSize = new Size(650, 622);
        BackColor = Canvas;
        ForeColor = Color.White;
        Font = new Font("Segoe UI", 10);
        var assembly = Assembly.GetExecutingAssembly();
        using (var stream = assembly.GetManifestResourceStream("brand.ico"))
        using (var icon = new Icon(stream, 32, 32))
            Icon = (Icon)icon.Clone();
        var logo = new PictureBox {
            Bounds = new Rectangle(32, 26, 44, 44), SizeMode = PictureBoxSizeMode.Zoom
        };
        using (var stream = assembly.GetManifestResourceStream("brand.png"))
        using (var image = Image.FromStream(stream, false, true))
            logo.Image = new Bitmap(image);
        var windowIcon = Icon;
        var headerImage = logo.Image;
        Disposed += delegate { windowIcon.Dispose(); headerImage.Dispose(); };
        Controls.Add(logo);
        TextAt("Hakengaisya", 86, 30, 355, 40, 19, true, Color.White);
        TextAt("WINDOWS    /    64-BIT", 469, 41, 169, 25, 9, true, Accent);
        bool update = File.Exists(Launcher);
        heading = TextAt(update ? "Update your workspace" : "Set up your workspace", 34, 91, 575, 47, 21, true, Color.White);
        intro = TextAt("Setup starts the new Hub and closes the old one. Finish uploads and save drafts first. Choose which clients to connect.", 37, 143, 573, 50, 10.5f, false, Secondary);
        TextAt("CLIENTS", 37, 208, 190, 24, 9, true, Accent);
        keyHeader = TextAt("PERSONAL INVITATION KEY   /   OPTIONAL", 246, 208, 362, 24, 9, true, Accent);
        for (int i = 0; i < Clients.Length; ++i)
        {
            var row = new Panel { Bounds = new Rectangle(38, 234 + 42 * i, 574, 40), BackColor = Surface };
            var key = new TextBox { UseSystemPasswordChar = true, BorderStyle = BorderStyle.FixedSingle,
                Bounds = new Rectangle(207, 7, 352, 26), MaxLength = 128, Enabled = false,
                BackColor = Canvas, ForeColor = Color.White, AccessibleName = Names[i] + " invitation" };
            var option = new CheckBox { Text = Names[i], Bounds = new Rectangle(15, 4, 185, 31),
                FlatStyle = FlatStyle.Standard, Cursor = Cursors.Hand };
            option.CheckedChanged += delegate { key.Enabled = option.Checked; if (!option.Checked) key.Clear(); };
            select[i] = option;
            keys[i] = key;
            row.Controls.Add(option);
            row.Controls.Add(key);
            Controls.Add(row);
        }
        TextAt("INSTALL LOCATION", 37, 464, 200, 23, 9, true, Accent);
        TextAt(BaseDir, 37, 488, 575, 47, 10, false, Secondary);
        status = TextAt("Blank keys keep existing pairings. You can also pair later.", 37, 552, 298, 54, 9, false, Secondary);
        cancel = ActionButton("Cancel", 346, 96, false);
        submit = ActionButton(update ? "Update" : "Install", 454, 158, true);
        cancel.Click += delegate { Close(); };
        submit.Click += Start;
        CancelButton = cancel;
        FormClosing += delegate(object s, FormClosingEventArgs e) { e.Cancel = running; };
    }

    void Start(object sender, EventArgs e)
    {
        if (done)
        {
            CheckAndOpen();
            return;
        }
        var chosen = new List<string>();
        var invitations = new string[Clients.Length];
        for (int i = 0; i < Clients.Length; ++i)
        {
            if (!select[i].Checked) continue;
            chosen.Add(Clients[i]);
            invitations[i] = keys[i].Text.Trim();
            if (invitations[i].Length != 0 && !System.Text.RegularExpressions.Regex.IsMatch(invitations[i], @"^hkw_[a-f0-9]{64}$"))
            {
                status.Text = "Enter a personal member key for " + Names[i] + " or leave it blank.";
                keys[i].Focus();
                return;
            }
        }
        running = true;
        foreach (var c in select) c.Parent.Enabled = false;
        submit.Enabled = cancel.Enabled = false;
        status.Text = "Installing and checking the new Hub...";
        string selection = chosen.Count == 0 ? "none" : String.Join(",", chosen);
        Task.Run(() => {
            installWarnings = Install(selection, invitations);
            installedBuild = File.ReadAllText(Path.Combine(BaseDir, "active-version")).Trim();
            if (!System.Text.RegularExpressions.Regex.IsMatch(installedBuild, "^[a-f0-9]{64}$"))
                throw new InvalidDataException("Unable to verify the selected build.");
            return InspectHub(installedBuild);
        }).ContinueWith(task =>
            BeginInvoke(new Action(() => Finish(task, invitations))));
    }

    void Finish(Task<HubState> task, string[] invitations)
    {
        try
        {
            if (task.IsFaulted) throw task.Exception.GetBaseException();
            keyHeader.Text = "CONNECTION STATUS";
            for (int i = 0; i < Clients.Length; ++i)
            {
                var row = select[i].Parent;
                row.Enabled = true;
                keys[i].Visible = select[i].Visible = false;
                var title = TextAt(Names[i], 15, 8, 185, 25, 10, false, Color.White);
                var summary = TextAt(!select[i].Checked ? "Unchanged" : String.IsNullOrEmpty(invitations[i]) ? "Registered" : "Registered and paired",
                    207, 8, 350, 25, 10, false, select[i].Checked ? Accent : Secondary);
                row.Controls.Add(title);
                row.Controls.Add(summary);
            }
            done = true;
            ShowHubState(task.Result);
            if (installWarnings != null && installWarnings.Length > 0)
                MessageBox.Show(this, String.Join(Environment.NewLine, installWarnings) + Environment.NewLine +
                    Environment.NewLine + Launcher, "Check the CLI launcher", MessageBoxButtons.OK, MessageBoxIcon.Warning);
        }
        catch (Exception err)
        {
            status.Text = "Setup did not finish. Check the error and retry.";
            MessageBox.Show(this, err.Message, Text, MessageBoxButtons.OK, MessageBoxIcon.Error);
        }
        finally
        {
            running = false;
            foreach (var k in keys) k.Clear();
            foreach (var c in select) c.Parent.Enabled = true;
            submit.Enabled = cancel.Enabled = true;
            Array.Clear(invitations, 0, invitations.Length);
        }
    }

    [STAThread]
    static int Main(string[] args)
    {
        if (args.Length == 1 && args[0] == "--verify-bundle")
        {
            string dir = Path.Combine(Path.GetTempPath(), "Hakengaisya-verify-" + Guid.NewGuid().ToString("N"));
            try
            {
                Unpack(dir);
                ReadWarnings(Run(Path.Combine(dir, "hakengaisya.exe"), "install --dry-run", null));
                Run(Path.Combine(dir, "runtime", "node.exe"), "--version", null);
                return 0;
            }
            catch { return 1; }
            finally { if (Directory.Exists(dir)) Directory.Delete(dir, true); }
        }
        if (args.Length != 0) return 2;
        Application.EnableVisualStyles();
        Application.SetCompatibleTextRenderingDefault(false);
        using (var setup = new Setup()) Application.Run(setup);
        return 0;
    }
}
