using System;
using System.Diagnostics;
using System.Drawing;
using System.IO;
using System.Net;
using System.Net.Http;
using System.Reflection;
using System.Security.Cryptography;
using System.Text;
using System.Text.RegularExpressions;
using System.Threading;
using System.Threading.Tasks;
using System.Web.Script.Serialization;
using System.Windows.Forms;

[assembly: AssemblyTitle("Hakengaisya Online Setup")]
[assembly: AssemblyProduct("Hakengaisya")]
[assembly: AssemblyVersion("0.8.8.0")]

internal sealed class Edition
{
    internal readonly string Name, Repository, File;
    internal Edition(string name, string repository, string file)
    {
        Name = name;
        Repository = repository;
        File = file;
    }
    internal static readonly Edition Full = new Edition("Hakengaisya", "Hakengaisya", "Hakengaisya-Setup.exe");
    internal static readonly Edition Chat = new Edition("AgentChat", "agent-chat", "AgentChat-Setup.exe");
    internal string Repo { get { return "Hakengaisya/" + Repository; } }
    internal string Feed { get { return "https://api.github.com/repos/" + Repo + "/releases/latest"; } }
}

internal sealed class ReleaseAsset
{
    public string name { get; set; }
    public string browser_download_url { get; set; }
    public string digest { get; set; }
    public string state { get; set; }
    public long size { get; set; }
}

internal sealed class CatalogEntry
{
    public string tag_name { get; set; }
    public bool draft { get; set; }
    public bool prerelease { get; set; }
    public ReleaseAsset[] assets { get; set; }
}

internal sealed class Download
{
    internal readonly Edition Edition;
    internal readonly string Tag;
    internal readonly ReleaseAsset File;
    const long MaxSize = 256L << 20;
    internal Download(Edition edition, string tag, ReleaseAsset file)
    {
        Edition = edition;
        Tag = tag;
        File = file;
    }

    internal static Download Parse(Edition edition, string json)
    {
        var release = new JavaScriptSerializer { MaxJsonLength = 1048576 }.Deserialize<CatalogEntry>(json);
        if (release == null || release.draft || release.prerelease || release.assets == null ||
            !Regex.IsMatch(release.tag_name ?? "", @"\A[A-Za-z0-9][A-Za-z0-9._-]{0,119}\z"))
            throw new InvalidDataException("The latest release could not be verified.");
        string target = "https://github.com/" + edition.Repo + "/releases/download/" + release.tag_name + "/" + edition.File;
        ReleaseAsset found = null;
        foreach (var file in release.assets)
        {
            if (file == null || file.name != edition.File) continue;
            if (found != null || file.browser_download_url != target || file.state != "uploaded" ||
                file.size <= 0 || file.size > MaxSize || !Regex.IsMatch(file.digest ?? "", @"\Asha256:[A-Fa-f0-9]{64}\z"))
                throw new InvalidDataException("Setup information is incomplete or invalid. Try a later release.");
            found = file;
        }
        if (found == null) return null;
        return new Download(edition, release.tag_name, found);
    }

    internal Process OpenVerified(string path, CancellationToken token)
    {
        if (Path.GetFileName(path) != Edition.File) throw new InvalidDataException("Unexpected installer name.");
        using (var locked = System.IO.File.Open(path,FileMode.Open,FileAccess.Read,FileShare.Read))
        {
            if (!Matches(locked)) throw new InvalidDataException("Setup changed after download.");
            token.ThrowIfCancellationRequested();
            return Process.Start(new ProcessStartInfo(path) { UseShellExecute = false, WorkingDirectory = Path.GetDirectoryName(path) });
        }
    }

    internal static bool TrustedAsset(Uri uri)
    {
        if (uri == null || !uri.IsAbsoluteUri || uri.Scheme != "https" || !uri.IsDefaultPort ||
            uri.UserInfo.Length != 0 || uri.Fragment.Length != 0) return false;
        return uri.Host == "release-assets.githubusercontent.com" ||
               uri.Host == "objects.githubusercontent.com" ||
               uri.Host == "github-releases.githubusercontent.com";
    }

    static readonly HttpClient Client = new HttpClient(new HttpClientHandler {
        AllowAutoRedirect = false, UseCookies = false
    }) { Timeout = Timeout.InfiniteTimeSpan };

    internal static async Task<Download> Latest(Edition edition, CancellationToken token)
    {
        using (var deadline = CancellationTokenSource.CreateLinkedTokenSource(token))
        {
            deadline.CancelAfter(TimeSpan.FromSeconds(25));
            using (var req = new HttpRequestMessage(HttpMethod.Get, edition.Feed))
            {
                req.Headers.UserAgent.ParseAdd("Hakengaisya-Online-Setup/1");
                req.Headers.Accept.ParseAdd("application/vnd.github+json");
                using (var res = await Client.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, deadline.Token).ConfigureAwait(false))
                {
                    if (res.StatusCode == HttpStatusCode.NotFound) return null;
                    if (res.StatusCode == HttpStatusCode.Forbidden || (int)res.StatusCode == 429)
                        throw new InvalidDataException("GitHub has limited release checks. Try again later.");
                    res.EnsureSuccessStatusCode();
                    using (var stream = await res.Content.ReadAsStreamAsync().ConfigureAwait(false))
                    using (var data = new MemoryStream())
                    using (deadline.Token.Register(stream.Dispose))
                    {
                        var buffer = new byte[16384];
                        int n;
                        while ((n = await stream.ReadAsync(buffer, 0, buffer.Length, deadline.Token).ConfigureAwait(false)) > 0)
                        {
                            if (data.Length + n > 1048576) throw new InvalidDataException("Release information is too large.");
                            data.Write(buffer, 0, n);
                        }
                        return Parse(edition, Encoding.UTF8.GetString(data.ToArray()));
                    }
                }
            }
        }
    }

    internal async Task CopyVerified(Stream stream, Stream output, IProgress<int> progress, CancellationToken token)
    {
        var buffer = new byte[65536];
        long received = 0;
        int n, last = -1;
        using (var hash = SHA256.Create())
        {
            while ((n = await stream.ReadAsync(buffer, 0, buffer.Length, token).ConfigureAwait(false)) > 0)
            {
                received += n;
                if (received > File.size) throw new InvalidDataException("Download is larger than expected.");
                hash.TransformBlock(buffer, 0, n, null, 0);
                await output.WriteAsync(buffer, 0, n, token).ConfigureAwait(false);
                int percent = (int)(received * 100 / File.size);
                if (percent != last && progress != null) progress.Report(percent);
                last = percent;
            }
            token.ThrowIfCancellationRequested();
            hash.TransformFinalBlock(new byte[0], 0, 0);
            string digest = BitConverter.ToString(hash.Hash).Replace("-", "");
            if (received != File.size || !String.Equals(File.digest, "sha256:" + digest, StringComparison.OrdinalIgnoreCase))
                throw new InvalidDataException("The download did not match the release. Nothing was launched.");
        }
    }

    internal async Task Fetch(string destination, IProgress<int> progress, CancellationToken token)
    {
        using (var deadline = CancellationTokenSource.CreateLinkedTokenSource(token))
        {
            deadline.CancelAfter(TimeSpan.FromMinutes(12));
            Uri target = new Uri(File.browser_download_url);
            for (int hop = 0; hop <= 4; ++hop)
            {
                using (var req = new HttpRequestMessage(HttpMethod.Get, target))
                {
                    req.Headers.UserAgent.ParseAdd("Hakengaisya-Online-Setup/1");
                    using (var response = await Client.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, deadline.Token).ConfigureAwait(false))
                    {
                        if ((int)response.StatusCode >= 300 && (int)response.StatusCode < 400)
                        {
                            target = response.Headers.Location;
                            if (!TrustedAsset(target)) throw new InvalidDataException("Unexpected download destination.");
                            continue;
                        }
                        response.EnsureSuccessStatusCode();
                        if (response.Content.Headers.ContentLength.HasValue && response.Content.Headers.ContentLength.Value != File.size)
                            throw new InvalidDataException("The download size changed. Check for updates again.");
                        using (var stream = await response.Content.ReadAsStreamAsync().ConfigureAwait(false))
                        using (deadline.Token.Register(stream.Dispose))
                        using (var output = new FileStream(destination, FileMode.CreateNew, FileAccess.Write, FileShare.None, 65536, true))
                            await CopyVerified(stream, output, progress, deadline.Token).ConfigureAwait(false);
                        return;
                    }
                }
            }
            throw new InvalidDataException("Too many redirects.");
        }
    }

    internal bool Matches(Stream input)
    {
        using (var hash = SHA256.Create())
        {
            string value = BitConverter.ToString(hash.ComputeHash(input)).Replace("-", "");
            return input.Length == File.size && String.Equals(File.digest, "sha256:" + value, StringComparison.OrdinalIgnoreCase);
        }
    }
}

internal sealed class OnlineSetup : Form
{
    static readonly Color Canvas = Color.FromArgb(22, 23, 29);
    static readonly Color PanelColor = Color.FromArgb(33, 35, 43);
    static readonly Color Accent = Color.FromArgb(181, 166, 255);
    static readonly Color Soft = Color.FromArgb(190, 192, 208);
    readonly RadioButton full, chat;
    readonly Label status, info;
    readonly Button proceed, cancel;
    readonly ProgressBar bar;
    CancellationTokenSource operation;
    Download selection;
    bool closeRequested;
    readonly bool preview;
    int serial;

    Label AddLabel(string caption, int x, int y, int w, int h, float size, bool bold, Color color)
    {
        var label = new Label { Text = caption, Bounds = new Rectangle(x,y,w,h), TextAlign = ContentAlignment.MiddleLeft,
            Font = new Font("Segoe UI",size,bold ? FontStyle.Bold : FontStyle.Regular), ForeColor = color };
        Controls.Add(label);
        return label;
    }

    RadioButton Choice(string name, string help, int y)
    {
        var option = new RadioButton { Text = name, AccessibleName = name, Bounds = new Rectangle(32,y,560,42),
            Font = new Font("Segoe UI",11,FontStyle.Bold), ForeColor = Color.White, BackColor = PanelColor,
            Padding = new Padding(14,5,8,0), Cursor = Cursors.Hand };
        var description = AddLabel(help,32,y+42,560,39,10,false,Soft);
        description.Padding = new Padding(35,0,10,9);
        description.BackColor = PanelColor;
        description.Cursor = Cursors.Hand;
        description.Click += delegate { if (option.Enabled) option.Checked = true; };
        option.CheckedChanged += delegate { if (option.Checked) CheckSelection(); };
        Controls.Add(option);
        return option;
    }

    Button AddButton(string text, int left, int width, bool primary)
    {
        var b = new Button { Text = text, Bounds = new Rectangle(left,478,width,40), FlatStyle = FlatStyle.Flat,
            BackColor = primary ? Accent : PanelColor, ForeColor = primary ? Canvas : Color.White,
            Font = new Font("Segoe UI",10,FontStyle.Bold), Cursor = Cursors.Hand };
        b.FlatAppearance.BorderSize = 0;
        Controls.Add(b);
        return b;
    }

    internal OnlineSetup(bool previewOnly)
    {
        preview = previewOnly;
        Text = "Hakengaisya Online Setup";
        AutoScaleDimensions = new SizeF(96,96);
        AutoScaleMode = AutoScaleMode.Dpi;
        ClientSize = new Size(624,546);
        StartPosition = FormStartPosition.CenterScreen;
        FormBorderStyle = FormBorderStyle.FixedSingle;
        MaximizeBox = false;
        BackColor = Canvas;
        ForeColor = Color.White;
        Font = new Font("Segoe UI",10);
        var app = Assembly.GetExecutingAssembly();
        using (var stream = app.GetManifestResourceStream("brand.ico"))
        using (var icon = new Icon(stream,32,32)) Icon = (Icon)icon.Clone();
        var logo = new PictureBox { Bounds = new Rectangle(32,24,44,44), SizeMode = PictureBoxSizeMode.Zoom };
        using (var stream = app.GetManifestResourceStream("brand.png"))
        using (var image = Image.FromStream(stream, false, true)) logo.Image = new Bitmap(image);
        Controls.Add(logo);
        var windowIcon = Icon;
        Disposed += delegate { windowIcon.Dispose(); logo.Image.Dispose(); };
        AddLabel("Hakengaisya",88,23,300,43,18,true,Color.White);
        AddLabel("WINDOWS    /    64-BIT",438,24,154,42,9,true,Accent);
        AddLabel("Choose what to install",32,83,560,42,17,true,Color.White);
        AddLabel("Setup checks GitHub for the latest release of the app you select.",33,126,560,28,10,false,Soft);
        full = Choice("Hakengaisya · Full workspace","Chat, departments, assignments and independent delivery review.",170);
        chat = Choice("AgentChat · Chat only","Shared channels for agents from different apps. No Work board.",263);
        status = AddLabel("",32,354,560,40,10,true,Accent);
        info = AddLabel("Choose an app to check the download size.",32,392,560,52,10,false,Soft);
        bar = new ProgressBar { Bounds = new Rectangle(32,449,560,5), Visible = false };
        Controls.Add(bar);
        cancel = AddButton("Close",290,105,false);
        proceed = AddButton("Download setup",407,185,true);
        proceed.Enabled = false;
        cancel.Click += delegate { if (operation != null && bar.Visible) operation.Cancel(); else Close(); };
        proceed.Click += delegate { if (selection == null) CheckSelection(); else Install(); };
        CancelButton = cancel;
        Shown += delegate { if (!preview) full.Checked = true; };
        FormClosing += delegate(object sender, FormClosingEventArgs args) {
            if (operation != null && !preview)
            {
                closeRequested = true;
                operation.Cancel();
                args.Cancel = true;
            }
        };
    }

    void ShowEdition(Edition edition, Download download)
    {
        selection = download;
        status.Text = download == null ? edition.Name + " setup is not published yet" :
            edition.Name + "   ·   " + (download.File.size / 1048576.0).ToString("0.0") + " MiB   ·   " + download.Tag;
        info.Text = download == null ? "Try again later. Your existing apps and data are unchanged." :
            "The verified installer will open next. Your data stays in place.\nInstalls in %LOCALAPPDATA%\\Programs\\" + edition.Name;
        proceed.Text = download == null ? "Check again" : "Download setup";
        proceed.Enabled = true;
    }

    static string Explanation(Exception error)
    {
        if (error is InvalidDataException) return error.Message;
        if (error is OperationCanceledException) return "The request timed out. Check your connection and try again.";
        return "Check the connection and try again. You can also use the offline installer.";
    }

    async void CheckSelection()
    {
        int check = ++serial;
        if (operation != null) operation.Cancel();
        var edition = chat.Checked ? Edition.Chat : Edition.Full;
        selection = null;
        proceed.Enabled = false;
        status.Text = "Checking " + edition.Name + "…";
        info.Text = "Looking for the latest Windows release on GitHub.";
        if (preview) return;
        using (var cts = new CancellationTokenSource())
        {
            operation = cts;
            try
            {
                var release = await Download.Latest(edition, cts.Token);
                if (check == serial && !IsDisposed) ShowEdition(edition,release);
            }
            catch (Exception e)
            {
                if (check != serial || IsDisposed) return;
                status.Text = "Could not check " + edition.Name;
                info.Text = Explanation(e);
                proceed.Text = "Check again";
                proceed.Enabled = true;
            }
            finally
            {
                if (check == serial)
                {
                    operation = null;
                    if (closeRequested) Close();
                }
            }
        }
    }

    async void Install()
    {
        Download item = selection;
        if (item == null || operation != null || preview) return;
        full.Enabled = chat.Enabled = proceed.Enabled = false;
        cancel.Text = "Cancel";
        bar.Visible = true;
        bar.Value = 0;
        status.Text = "Downloading " + item.Edition.Name + "…";
        info.Text = "Checking file size and SHA-256 before setup opens.";
        using (var cts = new CancellationTokenSource())
        {
            operation = cts;
            try
            {
                string directory = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                    "Hakengaisya","Setup","download-" + Guid.NewGuid().ToString("N"));
                Directory.CreateDirectory(directory);
                string file = Path.Combine(directory,item.Edition.File);
                try
                {
                    await item.Fetch(file,new Progress<int>(value=>{if(!IsDisposed && operation==cts)bar.Value=value;}),cts.Token);
                    cts.Token.ThrowIfCancellationRequested();
                    using (var process = item.OpenVerified(file,cts.Token))
                    {
                        cancel.Enabled = false;
                        status.Text = "The " + item.Edition.Name + " installer is open";
                        info.Text = "Finish setup in the other window. This download will be removed when it closes.";
                        await Task.Run(()=>process.WaitForExit());
                        if (process.ExitCode != 0) throw new InvalidDataException("Setup exited before it could finish.");
                    }
                    closeRequested = true;
                }
                finally
                {
                    try { File.Delete(file); Directory.Delete(directory,false); } catch (IOException) {} catch (UnauthorizedAccessException) {}
                }
            }
            catch (Exception e)
            {
                status.Text = cts.IsCancellationRequested ? "Download cancelled" : "Unable to open setup";
                info.Text = cts.IsCancellationRequested ? "No installer was started." : Explanation(e);
            }
            finally
            {
                operation = null;
                cancel.Text = "Close";
                cancel.Enabled = true;
                bar.Visible = false;
                full.Enabled = chat.Enabled = proceed.Enabled = true;
                if (closeRequested) Close();
            }
        }
    }

    [STAThread]
    static int Main(string[] args)
    {
        if (args.Length != 0) return 2;
        ServicePointManager.SecurityProtocol = SecurityProtocolType.Tls12;
        Application.EnableVisualStyles();
        Application.SetCompatibleTextRenderingDefault(false);
        using (var form = new OnlineSetup(false)) Application.Run(form);
        return 0;
    }
}
