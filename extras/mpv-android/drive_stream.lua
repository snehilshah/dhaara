-- drive_stream: play the ORIGINAL file behind a Google Drive link.
--
-- For mpv on Android. Paste a Drive link ("Open URL"); this swaps it for
-- Drive's API download address, so mpv streams the original file: full
-- quality, every audio and subtitle track, and seeking. Nothing is saved;
-- mpv only reads the parts it plays.
--
-- Works for files shared "anyone with the link". No sign-in: it uses an API
-- key that can only read files that are already shared that way. The key is
-- read from the file "drive-api-key" in this script's folder.
--
-- Loaded through mpv.conf:
--   script=/sdcard/Android/data/is.xyz.mpv/files/scripts/drive_stream.lua

local msg = require "mp.msg"

local here = debug.getinfo(1, "S").source:gsub("^@", ""):match("^(.*)/") or "."

local function read_key()
    local f = io.open(here .. "/drive-api-key", "r")
    if not f then return nil end
    local key = (f:read("*l") or ""):gsub("%s", "")
    f:close()
    return key ~= "" and key or nil
end

local function drive_id(url)
    url = url:gsub("^ytdl://", "")
    if not url:find("^https?://[%w%.]*google%.com/") then return nil end
    if url:find("^https?://www%.googleapis%.com/") then return nil end -- already rewritten
    return url:match("/file/d/([%w_-]+)") or url:match("[?&]id=([%w_-]+)")
end

mp.add_hook("on_load", 9, function()
    local url = mp.get_property("stream-open-filename", "")
    local id = drive_id(url)
    if not id then return end
    local key = read_key()
    if not key then
        msg.error("Drive: no drive-api-key file next to " .. here .. "/drive_stream.lua")
        mp.osd_message("Drive: API key file missing", 5)
        return
    end

    msg.info("Drive: streaming original file " .. id)
    mp.set_property("stream-open-filename",
        "https://www.googleapis.com/drive/v3/files/" .. id .. "?alt=media&supportsAllDrives=true&key=" .. key)
    -- Files shared before 2021 may need the link's resource key as well.
    local rk = url:match("[?&]resourcekey=([%w_-]+)")
    if rk then
        mp.set_property_native("file-local-options/http-header-fields",
            { "X-Goog-Drive-Resource-Keys: " .. id .. "/" .. rk })
    end
end)

