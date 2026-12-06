package org.openaquaphotos.frame;

import java.io.File;
import java.util.Collections;
import java.util.Comparator;
import java.util.HashMap;
import java.util.HashSet;
import java.util.List;
import java.util.Map;

final class AlbumOrder {
    static final int FOLDER_ORDER = 0;
    static final int NEWEST = 1;
    static final int SHUFFLE = 2;

    private AlbumOrder() {}

    static void apply(List<File> photos, int order, List<File> playing) {
        if (order == NEWEST) {
            Map<File, Long> modified = new HashMap<>();
            for (File photo : photos) modified.put(photo, photo.lastModified());
            // Keep the folder order when two files have the same timestamp.
            Collections.sort(photos, Comparator.comparingLong((File photo) -> modified.get(photo))
                    .reversed());
        } else if (order == SHUFFLE) {
            // Periodic rescans of an unchanged album keep the current playlist; any change reshuffles.
            if (photos.size() == playing.size() && new HashSet<>(photos).equals(new HashSet<>(playing))) {
                photos.clear();
                photos.addAll(playing);
            } else {
                Collections.shuffle(photos);
            }
        }
    }
}
