package org.openaquaphotos.frame;

import android.media.ExifInterface;
import java.io.File;
import java.io.FileInputStream;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.text.DateFormat;
import java.text.ParsePosition;
import java.text.SimpleDateFormat;
import java.util.Date;
import java.util.Locale;
import java.util.TimeZone;
import org.json.JSONException;
import org.json.JSONObject;

final class PhotoDetails {
    static final PhotoDetails EMPTY = new PhotoDetails("", "", "");

    final String uploader;
    final String taken;
    final String location;

    private PhotoDetails(String uploader, String taken, String location) {
        this.uploader = uploader;
        this.taken = taken;
        this.location = location;
    }

    static PhotoDetails read(File photo) {
        String uploader = uploader(photo);
        String taken = "";
        String location = "";
        try {
            ExifInterface exif = new ExifInterface(photo.getAbsolutePath());
            taken = date(exif.getAttribute(ExifInterface.TAG_DATETIME_ORIGINAL), "yyyy:MM:dd HH:mm:ss");
            if (taken.isEmpty()) taken = date(exif.getAttribute(ExifInterface.TAG_GPS_DATESTAMP), "yyyy:MM:dd");

            String area = exif.getAttribute(ExifInterface.TAG_GPS_AREA_INFORMATION);
            if (area != null && area.length() <= 100 && area.chars().noneMatch(Character::isISOControl)) {
                location = area.trim();
            }
            if (location.isEmpty()) {
                float[] coordinates = new float[2];
                if (exif.getLatLong(coordinates) && Float.isFinite(coordinates[0])
                        && Float.isFinite(coordinates[1]) && Math.abs(coordinates[0]) <= 90
                        && Math.abs(coordinates[1]) <= 180) {
                    location = String.format(Locale.getDefault(), "%.3f° %s, %.3f° %s",
                            Math.abs(coordinates[0]), coordinates[0] < 0 ? "S" : "N",
                            Math.abs(coordinates[1]), coordinates[1] < 0 ? "W" : "E");
                }
            }
        } catch (IOException | RuntimeException ignored) {
            // The photo can still be shown if the file lacks readable EXIF.
        }
        return new PhotoDetails(uploader, taken, location);
    }

    private static String uploader(File photo) {
        File file = new File(new File(photo.getParentFile(), ".aqua-info"), photo.getName());
        if (!file.isFile() || file.length() > 1024) return "";
        try (FileInputStream input = new FileInputStream(file)) {
            byte[] data = new byte[1025];
            int length = 0;
            int count;
            while (length < data.length && (count = input.read(data, length, data.length - length)) > 0) {
                length += count;
            }
            if (length == data.length) return "";
            JSONObject entry = new JSONObject(new String(data, 0, length, StandardCharsets.UTF_8));
            if (entry.optLong("size", -1) == photo.length()
                    && entry.optLong("modified", -1) == photo.lastModified() / 1000) {
                String name = entry.optString("uploader", "").trim();
                if (name.codePointCount(0, name.length()) <= 80 && name.chars().noneMatch(Character::isISOControl)) {
                    return name;
                }
            }
        } catch (IOException | JSONException | RuntimeException ignored) {
            // Photos without an upload record have no uploader attribution.
        }
        return "";
    }

    private static String date(String input, String pattern) {
        if (input == null) return "";
        SimpleDateFormat format = new SimpleDateFormat(pattern, Locale.ROOT);
        TimeZone utc = TimeZone.getTimeZone("UTC");
        format.setTimeZone(utc);
        format.setLenient(false);
        ParsePosition position = new ParsePosition(0);
        Date parsed = format.parse(input, position);
        if (parsed == null || position.getIndex() != input.length()) return "";
        DateFormat display = DateFormat.getDateInstance(DateFormat.MEDIUM);
        display.setTimeZone(utc);
        return display.format(parsed);
    }
}
