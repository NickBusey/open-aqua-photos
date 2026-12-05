package org.openaquaphotos.frame;

import java.io.File;
import java.util.Collections;
import java.util.Comparator;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.Random;

final class AlbumOrder {
    static final int FOLDER_ORDER = 0;
    static final int NEWEST = 1;
    static final int SHUFFLE = 2;

    private AlbumOrder() {}

    static void apply(List<File> photos, int order, long shuffleSeed) {
        if (order == NEWEST) {
            Map<File, Long> modified = new HashMap<>();
            for (File photo : photos) modified.put(photo, photo.lastModified());
            // Keep the folder order when two files have the same timestamp.
            Collections.sort(photos, Comparator.comparingLong((File photo) -> modified.get(photo))
                    .reversed());
        } else if (order == SHUFFLE) {
            // Keep a stable playlist across rescans so Previous goes back to the prior item.
            Collections.shuffle(photos, new Random(shuffleSeed));
        }
    }
}
