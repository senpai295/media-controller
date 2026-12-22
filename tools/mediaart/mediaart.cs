using System;
using System.Runtime.InteropServices.WindowsRuntime;
using Windows.Media.Control;
using Windows.Storage.Streams;

// Prints the current media session's cover art as a data: URI on stdout.
// Exit codes: 0 = ok, 1 = no session, 2 = no thumbnail, 3 = bad size.
class MediaArt {
    static T Wait<T>(Windows.Foundation.IAsyncOperation<T> op) {
        return op.AsTask().GetAwaiter().GetResult();
    }

    static int Main() {
        var mgr = Wait(GlobalSystemMediaTransportControlsSessionManager.RequestAsync());
        var session = mgr.GetCurrentSession();
        if (session == null) { Console.Error.WriteLine("no session"); return 1; }

        var props = Wait(session.TryGetMediaPropertiesAsync());
        if (props == null || props.Thumbnail == null) { Console.Error.WriteLine("no thumbnail"); return 2; }

        var s = Wait(props.Thumbnail.OpenReadAsync());
        ulong sizeL = s.Size;
        if (sizeL == 0 || sizeL > 2097152) { Console.Error.WriteLine("bad size " + sizeL); return 3; }
        uint size = (uint)sizeL;

        using (var input = s.GetInputStreamAt(0))
        using (var reader = new DataReader(input)) {
            Wait(reader.LoadAsync(size));
            var bytes = new byte[size];
            reader.ReadBytes(bytes);
            Console.Out.Write("data:" + s.ContentType + ";base64," + Convert.ToBase64String(bytes));
        }
        return 0;
    }
}
