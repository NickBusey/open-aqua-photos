package org.openaquaphotos.frame;

import android.graphics.Bitmap;
import android.util.LruCache;
import java.io.File;

/** Bounded memory cache shared by on-demand loading and neighbor preloading. */
final class PhotoCache {
    private final LruCache<File, Entry> images = new LruCache<File, Entry>(48 * 1024 * 1024) {
        @Override protected int sizeOf(File file, Entry entry) {
            return entry.bitmap.getAllocationByteCount();
        }
    };

    private static final class Entry {
        final Bitmap bitmap;
        final long modified;
        final long size;

        Entry(Bitmap bitmap, long modified, long size) {
            this.bitmap = bitmap;
            this.modified = modified;
            this.size = size;
        }

        boolean matches(long otherModified, long otherSize) {
            return modified == otherModified && size == otherSize;
        }
    }

    Bitmap find(File file) {
        Entry entry = images.get(file);
        return entry != null && entry.matches(file.lastModified(), file.length())
                ? entry.bitmap : null;
    }

    Bitmap load(File file) {
        long modified = file.lastModified();
        long size = file.length();
        Entry cached = images.get(file);
        if (cached != null && cached.matches(modified, size)) return cached.bitmap;

        Bitmap bitmap = PhotoLibrary.read(file);
        if (bitmap != null && file.lastModified() == modified && file.length() == size) {
            images.put(file, new Entry(bitmap, modified, size));
        }
        return bitmap;
    }
}
