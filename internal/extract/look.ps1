# Namakaran's eyes: uses parts built into Windows to read pictures, scanned PDFs and videos.
# One request per line on standard input: {"path":"...","kind":"image|pdf|video","out":"..."}. One JSON reply per line.
# It writes only the small preview named in "out". It never changes the file it looks at.
$ErrorActionPreference = 'Stop'
[Console]::InputEncoding = [Console]::OutputEncoding = New-Object Text.UTF8Encoding $false
Add-Type -AssemblyName System.Runtime.WindowsRuntime
$null = [Windows.Storage.StorageFile, Windows.Storage, ContentType = WindowsRuntime]
$null = [Windows.Storage.Streams.InMemoryRandomAccessStream, Windows.Storage.Streams, ContentType = WindowsRuntime]
$null = [Windows.Graphics.Imaging.BitmapDecoder, Windows.Graphics, ContentType = WindowsRuntime]
$null = [Windows.Media.Ocr.OcrEngine, Windows.Foundation, ContentType = WindowsRuntime]
$null = [Windows.Data.Pdf.PdfDocument, Windows.Data.Pdf, ContentType = WindowsRuntime]
$null = [Windows.Storage.FileProperties.StorageItemThumbnail, Windows.Storage, ContentType = WindowsRuntime]

$ways = [WindowsRuntimeSystemExtensions].GetMethods() | Where-Object { $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 }
$typed = $ways | Where-Object { $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation`1' } | Select-Object -First 1
$plain = $ways | Where-Object { $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncAction' } | Select-Object -First 1
function Wait-Result($op, [type]$type) { $t = $typed.MakeGenericMethod($type).Invoke($null, @($op)); $t.Wait(); $t.Result }
function Wait-Done($op) { $plain.Invoke($null, @($op)).Wait() }

$ocr = [Windows.Media.Ocr.OcrEngine]::TryCreateFromUserProfileLanguages()

# Draws the picture in $stream at most $side pixels long, the right way up.
function Get-Bitmap($stream, [int]$side) {
    $d = Wait-Result ([Windows.Graphics.Imaging.BitmapDecoder]::CreateAsync($stream)) ([Windows.Graphics.Imaging.BitmapDecoder])
    $t = New-Object Windows.Graphics.Imaging.BitmapTransform
    $scale = [Math]::Min(1.0, $side / [Math]::Max($d.PixelWidth, $d.PixelHeight))
    $t.ScaledWidth = [Math]::Max(1, [int]($d.PixelWidth * $scale)); $t.ScaledHeight = [Math]::Max(1, [int]($d.PixelHeight * $scale))
    $t.InterpolationMode = 'Fant'
    Wait-Result ($d.GetSoftwareBitmapAsync('Bgra8', 'Premultiplied', $t, 'RespectExifOrientation', 'ColorManageToSRgb')) ([Windows.Graphics.Imaging.SoftwareBitmap])
}
function Save-Preview($stream, [string]$out) {
    $b = Get-Bitmap $stream 1024
    $m = New-Object Windows.Storage.Streams.InMemoryRandomAccessStream
    $e = Wait-Result ([Windows.Graphics.Imaging.BitmapEncoder]::CreateAsync([Windows.Graphics.Imaging.BitmapEncoder]::JpegEncoderId, $m)) ([Windows.Graphics.Imaging.BitmapEncoder])
    $e.SetSoftwareBitmap($b); Wait-Done ($e.FlushAsync()); $b.Dispose()
    $m.Seek(0)
    $f = [IO.File]::Create($out)
    try { [IO.WindowsRuntimeStreamExtensions]::AsStreamForRead($m).CopyTo($f) } finally { $f.Dispose(); $m.Dispose() }
}
function Read-Words($stream) {
    if (-not $ocr) { return '' }
    $b = Get-Bitmap $stream ([Math]::Min(2400, [Windows.Media.Ocr.OcrEngine]::MaxImageDimension))
    $r = Wait-Result ($ocr.RecognizeAsync($b)) ([Windows.Media.Ocr.OcrResult]); $b.Dispose()
    ($r.Lines | ForEach-Object { $_.Text }) -join "`n"
}

# When and where a photo or video was taken, as far as the file says.
function Read-Origin($file, $a) {
    $names = [string[]]('System.Photo.DateTaken', 'System.Media.DateEncoded', 'System.GPS.LatitudeDecimal', 'System.GPS.LongitudeDecimal')
    foreach ($p in (Wait-Result ($file.Properties.RetrievePropertiesAsync($names)) ([Collections.Generic.IDictionary[string, object]]))) {
        if ($null -eq $p.Value) { continue }
        if ($p.Key -like '*Latitude*') { $a.lat = $p.Value } elseif ($p.Key -like '*Longitude*') { $a.lon = $p.Value }
        elseif ($p.Value.Year -gt 1990) { $a.day = $p.Value.LocalDateTime.ToString('yyyy-MM-dd', [Globalization.CultureInfo]::InvariantCulture) }
    }
}

while ($null -ne ($line = [Console]::In.ReadLine())) {
    $a = @{ text = ''; err = ''; day = ''; lat = 0.0; lon = 0.0 }
    $s = $null
    try {
        $q = $line | ConvertFrom-Json
        $file = Wait-Result ([Windows.Storage.StorageFile]::GetFileFromPathAsync($q.path)) ([Windows.Storage.StorageFile])
        if ($q.kind -eq 'pdf') {
            $doc = Wait-Result ([Windows.Data.Pdf.PdfDocument]::LoadFromFileAsync($file)) ([Windows.Data.Pdf.PdfDocument])
            $page = $doc.GetPage(0)
            $s = New-Object Windows.Storage.Streams.InMemoryRandomAccessStream
            $o = New-Object Windows.Data.Pdf.PdfPageRenderOptions
            $o.DestinationWidth = 1600
            Wait-Done ($page.RenderToStreamAsync($s, $o)); $page.Dispose()
        } elseif ($q.kind -eq 'video') {
            $s = Wait-Result ($file.GetThumbnailAsync('VideosView', 1024)) ([Windows.Storage.FileProperties.StorageItemThumbnail])
            if (-not $s -or $s.Type -ne 'Image') { throw 'no picture could be taken from this video' }
        } else {
            $s = Wait-Result ($file.OpenReadAsync()) ([Windows.Storage.Streams.IRandomAccessStreamWithContentType])
        }
        if ($q.kind -ne 'pdf') { try { Read-Origin $file $a } catch { } }
        $a.text = Read-Words $s
        $s.Seek(0)
        Save-Preview $s $q.out
    } catch {
        $e = $_.Exception; while ($e.InnerException) { $e = $e.InnerException }
        $a.err = $e.Message.Trim()
    } finally { if ($s) { $s.Dispose() } }
    [Console]::Out.WriteLine((ConvertTo-Json $a -Compress))
}
