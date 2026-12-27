#import <AppKit/AppKit.h>
#import <CoreGraphics/CoreGraphics.h>
#include <limits.h>
#include <mach/machine.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

// Test only the window owned by the process launched by test-macos-app.py.
// Never locate or quit another installation by name or bundle identifier.
int main(int argc, char **argv) {
    @autoreleasepool {
        if (argc != 4) return 2;
        char *end = NULL;
        long pid = strtol(argv[1], &end, 10);
        if (pid <= 1 || pid > INT_MAX || *end != '\0') return 2;
        NSRunningApplication *app = [NSRunningApplication runningApplicationWithProcessIdentifier:(pid_t)pid];
        NSString *path = [NSString stringWithUTF8String:argv[2]];
        if (!app || ![app.executableURL.path isEqualToString:path]) return 3;
        if (!strcmp(argv[3], "intel")) return app.executableArchitecture == CPU_TYPE_X86_64 ? 0 : 6;
        if (!strcmp(argv[3], "quit")) return [app terminate] ? 0 : 4;
        if (strcmp(argv[3], "bounds")) return 2;

        NSArray *windows = CFBridgingRelease(CGWindowListCopyWindowInfo(
            kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID));
        for (NSDictionary *win in windows) {
            if ([win[(id)kCGWindowOwnerPID] intValue] != pid || [win[(id)kCGWindowLayer] intValue] != 0) continue;
            NSDictionary *rect = win[(id)kCGWindowBounds];
            printf("%d %d\n", [rect[@"Width"] intValue], [rect[@"Height"] intValue]);
            return 0;
        }
        return 5;
    }
}
