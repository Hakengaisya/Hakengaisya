using System;
using System.Drawing;
using System.Drawing.Imaging;
using System.IO;
using System.Net;
using System.Reflection;
using System.Security.Cryptography;
using System.Text;
using System.Threading;
using System.Windows.Forms;
using System.Web.Script.Serialization;

internal static class OnlineSetupTests
{
    static void Check(bool condition, string message)
    {
        if (!condition) throw new InvalidOperationException(message);
    }

    static void Reject(Action operation)
    {
        try { operation(); }
        catch (InvalidDataException) { return; }
        throw new InvalidOperationException("Invalid release accepted");
    }

    static string Fixture(Edition edition, byte[] data)
    {
        string digest;
        using (var hash = SHA256.Create())
            digest = BitConverter.ToString(hash.ComputeHash(data)).Replace("-", "").ToLowerInvariant();
        return new JavaScriptSerializer().Serialize(new CatalogEntry {
            tag_name = "build-1234",
            assets = new[] { new ReleaseAsset { name = edition.File, size = data.Length,
                state = "uploaded", digest = "sha256:" + digest,
                browser_download_url = "https://github.com/" + edition.Repo + "/releases/download/build-1234/" + edition.File } }
        });
    }

    static void Copy(Download item, byte[] input, CancellationToken token)
    {
        using (var source = new MemoryStream(input))
        using (var output = new MemoryStream())
        {
            item.CopyVerified(source,output,null,token).GetAwaiter().GetResult();
            output.Position = 0;
            Check(item.Matches(output),"Unexpected output hash.");
        }
    }

    static void Preview(Edition edition, Download download, string name)
    {
        using (var form = new OnlineSetup(true))
        {
            form.ShowInTaskbar = false;
            form.Opacity = 0;
            form.Show();
            var flags = BindingFlags.Instance | BindingFlags.NonPublic;
            var type = typeof(OnlineSetup);
            var radio = (RadioButton)type.GetField(edition == Edition.Chat ? "chat" : "full",flags).GetValue(form);
            radio.Checked = true;
            type.GetMethod("ShowEdition",flags).Invoke(form,new object[]{edition, download});
            var selected = (Download)type.GetField("selection",flags).GetValue(form);
            Check(selected == download && radio.Checked,"Selection mismatch");
            var button = (Button)type.GetField("proceed",flags).GetValue(form);
            Check(button.Text == (download == null ? "Check again" : "Download setup"),"Incorrect download action");
            Application.DoEvents();
            using (var image = new Bitmap(form.Width,form.Height))
            {
                form.DrawToBitmap(image,new Rectangle(Point.Empty,form.Size));
                image.Save(name,ImageFormat.Png);
            }
            form.Close();
        }
    }

    static void TestHandoff(Edition edition)
    {
        string home = Path.Combine(Environment.CurrentDirectory, "handoff-" + Guid.NewGuid().ToString("N"));
        Directory.CreateDirectory(home);
        string file = Path.Combine(home, edition.File);
        try
        {
            // Only the test executable is launched. No live setup or client registration runs.
            byte[] fixture = File.ReadAllBytes(Assembly.GetExecutingAssembly().Location);
            var item = Download.Parse(edition,Fixture(edition,fixture));
            File.WriteAllBytes(file,fixture);
            using (var child = item.OpenVerified(file, CancellationToken.None))
            {
                Check(child.WaitForExit(8000) && child.ExitCode == 0, "Test handoff failed");
            }
            File.WriteAllBytes(file,new byte[100]);
            Reject(()=>item.OpenVerified(file,CancellationToken.None));
        }
        finally
        {
            if(File.Exists(file)) File.Delete(file);
            Directory.Delete(home,false);
        }
    }

    static void Test(Edition edition)
    {
        var bytes = Encoding.UTF8.GetBytes("simulated payload");
        string fixture = Fixture(edition,bytes);
        var item = Download.Parse(edition,fixture);
        Check(item != null && item.Edition == edition,"Wrong application");
        Check(Download.Parse(edition == Edition.Full ? Edition.Chat : Edition.Full,fixture) == null,"Cross-edition fallback");
        Reject(()=>Download.Parse(edition,fixture.Replace("github.com/","github.com.invalid/")));
        Reject(()=>Download.Parse(edition,fixture.Replace("sha256:", "other:")));
        Reject(()=>Download.Parse(edition,fixture.Replace("build-1234", "../release")));
        Reject(()=>Download.Parse(edition,fixture.Replace("uploaded", "open")));
        Copy(item,bytes,CancellationToken.None);
        Reject(()=>Copy(item,new byte[bytes.Length],CancellationToken.None));
        Reject(()=>Copy(item,new byte[bytes.Length - 1],CancellationToken.None));
        Reject(()=>Copy(item,new byte[bytes.Length + 1],CancellationToken.None));
        bool cancelled = false;
        try { Copy(item,bytes,new CancellationToken(true)); }
        catch(OperationCanceledException) { cancelled = true; }
        Check(cancelled,"Cancellation ignored");
        Console.WriteLine("PASS " + edition.Name + " release validation, selection, digest, truncation and cancellation");
    }

    [STAThread]
    static int Main(string[] args)
    {
        string name = Path.GetFileName(Assembly.GetExecutingAssembly().Location);
        if (name == Edition.Chat.File || name == Edition.Full.File) return 0;
        ServicePointManager.SecurityProtocol = SecurityProtocolType.Tls12;
        Application.EnableVisualStyles();
        Application.SetCompatibleTextRenderingDefault(false);
        Test(Edition.Full);
        Test(Edition.Chat);
        TestHandoff(Edition.Full);
        TestHandoff(Edition.Chat);
        Console.WriteLine("PASS verified handoff with two local stand-ins and rejection after tampering");
        Check(Download.TrustedAsset(new Uri("https://release-assets.githubusercontent.com/assets/file")),"Release host rejected");
        foreach(string invalid in new[]{"http://objects.githubusercontent.com/a","https://github.com.fake.test/a",
            "https://release-assets.githubusercontent.com.evil.test/a","https://name@objects.githubusercontent.com/a",
            "https://objects.githubusercontent.com:777/a","https://example.org/a"})
            Check(!Download.TrustedAsset(new Uri(invalid)),"Unexpected redirect accepted");
        Preview(Edition.Full,Download.Parse(Edition.Full,Fixture(Edition.Full,new byte[250])),"preview-full.png");
        Preview(Edition.Chat,null,"preview-unavailable.png");
        if(args.Length==1 && args[0]=="--live")
        {
            foreach(var edition in new[]{Edition.Full,Edition.Chat})
            {
                var item=Download.Latest(edition,CancellationToken.None).GetAwaiter().GetResult();
                if(item==null){Console.WriteLine(edition.Name+" has no current installer.");continue;}
                Preview(edition,item,"live-"+edition.Name+".png");
                string file = Path.Combine(Environment.CurrentDirectory,"verify-"+Guid.NewGuid().ToString("N")+".bin");
                try {
                    item.Fetch(file,null,CancellationToken.None).GetAwaiter().GetResult();
                    using(var stream=File.OpenRead(file)) Check(item.Matches(stream),"Live payload differs");
                    Console.WriteLine("PASS " + edition.Name + " " + item.Tag + " " + item.File.size + " bytes. No launch.");
                }
                finally { if(File.Exists(file))File.Delete(file); }
            }
        }
        return 0;
    }
}
