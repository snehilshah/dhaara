# Full-quality Google Drive videos in mpv on Android

When mpv opens a Drive link, it usually gets Drive's web-player copy,
which has lower quality, one audio track and no subtitles.
`drive_stream.lua` swaps a pasted Drive link for Drive's API download
address instead. mpv then streams the **original file**, with every audio
and subtitle track and with seeking. Nothing is saved to the phone; mpv
only reads the parts it plays.

It works for files shared **"anyone with the link"**. There's no sign-in.
It uses a Google API key, which can only read files that are already
shared that way.

## Setup

1. **API key.** In a Google Cloud project with the Drive API enabled,
   create an API key restricted to the Drive API:

   ```
   gcloud services enable apikeys.googleapis.com
   gcloud services api-keys create --display-name=drive-stream \
       --api-target=service=drive.googleapis.com
   ```

   Treat the key as private. Anyone holding it can use your project's
   quota.

2. **Copy the script and key to the phone** (over adb, with mpv-android,
   package `is.xyz.mpv`, installed):

   ```
   D=/sdcard/Android/data/is.xyz.mpv/files/scripts
   adb shell mkdir -p $D
   adb push drive_stream.lua $D/
   echo 'YOUR_API_KEY' > drive-api-key && adb push drive-api-key $D/ && rm drive-api-key
   ```

3. **Load it.** In mpv, go to Settings → Advanced → Edit mpv.conf and add:

   ```
   script=/sdcard/Android/data/is.xyz.mpv/files/scripts/drive_stream.lua
   ```

## Use

1. Share the folder or file in Drive as "anyone with the link".
2. In the Drive app, open the video's menu and tap **Copy link**.
3. In mpv, tap **Open URL**, paste the link and press **OK**.

Avoid Drive's **Send a copy** and **Open with**. Both hand mpv the whole
file, which Drive downloads to the phone first.

The title mpv shows is the one stored inside the file, which may not be
the episode name.
