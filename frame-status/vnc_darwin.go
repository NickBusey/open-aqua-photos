//go:build darwin && cgo

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AppKit
#include <AppKit/AppKit.h>
#include <stdlib.h>

static int openFrameScreenSharing(const char *value) {
    @autoreleasepool {
        NSWorkspace *workspace = [NSWorkspace sharedWorkspace];
        NSURL *viewer = [workspace URLForApplicationWithBundleIdentifier:@"com.apple.ScreenSharing"];
        NSURL *target = [NSURL URLWithString:[NSString stringWithUTF8String:value]];
        if (!viewer || !target) return 0;
        [workspace openURLs:@[target]
           withApplicationAtURL:viewer
                   configuration:[NSWorkspaceOpenConfiguration configuration]
               completionHandler:nil];
        return 1;
    }
}
*/
import "C"

import (
	"fmt"
	"net/url"
	"unsafe"
)

func openScreenSharingWithPassword(target url.URL, password string) (bool, error) {
	target.User = url.UserPassword("", password)
	value := C.CString(target.String())
	defer C.free(unsafe.Pointer(value))
	// Deliver the URL through Launch Services so the password stays out of argv.
	if C.openFrameScreenSharing(value) == 0 {
		return true, fmt.Errorf("could not open macOS Screen Sharing")
	}
	return true, nil
}
