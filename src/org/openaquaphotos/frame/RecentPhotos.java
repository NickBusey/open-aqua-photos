package org.openaquaphotos.frame;

import android.content.SharedPreferences;
import java.io.File;
import java.util.ArrayList;
import java.util.Collections;
import java.util.Comparator;
import java.util.HashSet;
import java.util.List;
import java.util.Set;

final class RecentPhotos {
    // Covers filesystems that truncate modification times to whole seconds.
    private static final long TIMESTAMP_SLACK_MS = 1000L;
    private final SharedPreferences prefs;

    RecentPhotos(SharedPreferences prefs) {
        this.prefs = prefs;
    }

    Snapshot update(File folder, List<File> photos) {
        String seenKey = "seen:" + folder.getPath();
        String unreadKey = "unread:" + folder.getPath();
        String scannedKey = "scanned:" + folder.getPath();
        long scannedAt = System.currentTimeMillis();
        long previousScan = prefs.getLong(scannedKey, 0) - TIMESTAMP_SLACK_MS;
        Set<String> seen = prefs.getStringSet(seenKey, null);
        Set<String> priorUnread = prefs.getStringSet(unreadKey, Collections.emptySet());
        Set<String> current = new HashSet<>();
        Set<String> unread = new HashSet<>();
        List<File> added = new ArrayList<>();
        boolean newArrival = false;
        for (File photo : photos) {
            String path = photo.getPath();
            current.add(path);
            // Renames and Trash restores keep the old modification time, so they are not new arrivals.
            boolean isNew = seen != null && !seen.contains(path) && photo.lastModified() >= previousScan;
            if (isNew || priorUnread.contains(path)) {
                added.add(photo);
                unread.add(path);
            }
            newArrival |= isNew;
        }
        if (!current.equals(seen) || !unread.equals(priorUnread)) {
            prefs.edit().putStringSet(seenKey, current).putStringSet(unreadKey, unread)
                    .putLong(scannedKey, scannedAt).apply();
        }
        added.sort(Comparator.comparingLong(File::lastModified).reversed().thenComparing(File::getName));
        return new Snapshot(added, newArrival);
    }

    void acknowledge(File folder) {
        prefs.edit().remove("unread:" + folder.getPath()).apply();
    }

    static final class Snapshot {
        final List<File> photos;
        final boolean newArrival;

        Snapshot(List<File> photos, boolean newArrival) {
            this.photos = photos;
            this.newArrival = newArrival;
        }
    }
}
