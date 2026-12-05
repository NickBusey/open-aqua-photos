package org.openaquaphotos.frame;

import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.Matrix;
import android.media.ExifInterface;
import java.io.File;
import java.io.IOException;
import java.util.ArrayList;
import java.util.Collections;
import java.util.Comparator;
import java.util.HashSet;
import java.util.List;
import java.util.Locale;
import java.util.Set;

final class PhotoLibrary {
    static final int MAX_DIMENSION = 2560;
    private static final Comparator<File> BY_NAME =
            Comparator.comparing(File::getName, String.CASE_INSENSITIVE_ORDER)
                    .thenComparing(File::getName);

    private PhotoLibrary() {}

    static List<File> scan(File folder) {
        List<File> photos = new ArrayList<>();
        try {
            collect(folder, folder.getCanonicalPath(), new HashSet<>(), photos);
        } catch (IOException | SecurityException ignored) {
            // A removed card or an inaccessible folder is an empty album.
        }
        return photos;
    }

    private static void collect(File folder, String root, Set<String> visited, List<File> photos)
            throws IOException {
        String path = folder.getCanonicalPath();
        if ((!path.equals(root) && !path.startsWith(root + File.separator)) || !visited.add(path)) {
            return;
        }
        File[] children = folder.listFiles();
        if (children == null) return;
        List<File> directories = new ArrayList<>();
        List<File> images = new ArrayList<>();
        for (File child : children) {
            if (child.getName().startsWith(".")) continue;
            if (child.isDirectory()) directories.add(child);
            else if (isImage(child.getName())) images.add(child);
        }
        Collections.sort(images, BY_NAME);
        Collections.sort(directories, BY_NAME);
        photos.addAll(images);
        for (File directory : directories) collect(directory, root, visited, photos);
    }

    private static boolean isImage(String name) {
        String lower = name.toLowerCase(Locale.ROOT);
        return lower.endsWith(".jpg") || lower.endsWith(".jpeg") ||
                lower.endsWith(".png") || lower.endsWith(".webp");
    }

    static Bitmap read(File photo) {
        return read(photo, MAX_DIMENSION);
    }

    static Bitmap read(File photo, int maxDimension) {
        BitmapFactory.Options info = new BitmapFactory.Options();
        info.inJustDecodeBounds = true;
        String path = photo.getAbsolutePath();
        BitmapFactory.decodeFile(path, info);
        if (info.outWidth <= 0 || info.outHeight <= 0) return null;

        BitmapFactory.Options options = new BitmapFactory.Options();
        options.inSampleSize = 1;
        int length = Math.max(info.outWidth, info.outHeight);
        while (length / options.inSampleSize > maxDimension) options.inSampleSize *= 2;
        Bitmap image = BitmapFactory.decodeFile(path, options);
        if (image == null) return null;

        try {
            ExifInterface exif = new ExifInterface(path);
            Matrix matrix = orientation(exif.getAttributeInt(
                    ExifInterface.TAG_ORIENTATION, ExifInterface.ORIENTATION_NORMAL));
            if (matrix.isIdentity()) return image;
            Bitmap rotated = Bitmap.createBitmap(image, 0, 0, image.getWidth(), image.getHeight(),
                    matrix, true);
            if (rotated != image) image.recycle();
            return rotated;
        } catch (IOException | RuntimeException ignored) {
            return image;
        }
    }

    private static Matrix orientation(int value) {
        Matrix matrix = new Matrix();
        switch (value) {
            case ExifInterface.ORIENTATION_FLIP_HORIZONTAL: matrix.setScale(-1, 1); break;
            case ExifInterface.ORIENTATION_ROTATE_180: matrix.setRotate(180); break;
            case ExifInterface.ORIENTATION_FLIP_VERTICAL: matrix.setScale(1, -1); break;
            case ExifInterface.ORIENTATION_TRANSPOSE:
                matrix.setRotate(90);
                matrix.postScale(-1, 1);
                break;
            case ExifInterface.ORIENTATION_ROTATE_90: matrix.setRotate(90); break;
            case ExifInterface.ORIENTATION_TRANSVERSE:
                matrix.setRotate(-90);
                matrix.postScale(-1, 1);
                break;
            case ExifInterface.ORIENTATION_ROTATE_270: matrix.setRotate(-90); break;
            default: break;
        }
        return matrix;
    }

    static int quarterTurn(File photo) {
        try {
            ExifInterface exif = new ExifInterface(photo.getAbsolutePath());
            switch (exif.getAttributeInt(ExifInterface.TAG_ORIENTATION, ExifInterface.ORIENTATION_NORMAL)) {
                case ExifInterface.ORIENTATION_TRANSPOSE:
                case ExifInterface.ORIENTATION_ROTATE_90:
                    return 90;
                case ExifInterface.ORIENTATION_TRANSVERSE:
                case ExifInterface.ORIENTATION_ROTATE_270:
                    return -90;
                default:
                    return 0;
            }
        } catch (IOException | RuntimeException ignored) {
            return 0;
        }
    }
}
