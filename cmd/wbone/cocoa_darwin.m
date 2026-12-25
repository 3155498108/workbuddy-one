// cocoa_darwin.m AppKit 胶水：Dock 图标 / 菜单栏 / 重新打开事件。
#import <Cocoa/Cocoa.h>

extern void wboneOnReopen(void);
extern void wboneOnQuit(void);

@interface WBAppDelegate : NSObject <NSApplicationDelegate>
- (void)wbShowWindow:(id)sender;
- (void)wbQuitNow:(id)sender;
@end

@implementation WBAppDelegate

- (void)wbShowWindow:(id)sender {
    wboneOnReopen();
}

- (void)wbQuitNow:(id)sender {
    wboneOnQuit();
}

// 点击 Dock 图标、或在 Launchpad / Spotlight / Finder 里重新打开已运行的实例。
- (BOOL)applicationShouldHandleReopen:(NSApplication *)sender hasVisibleWindows:(BOOL)flag {
    wboneOnReopen();
    return YES;
}

// Cmd+Q / 菜单退出：交给 Go 侧收尾（kill 浏览器进程组、删临时 profile、os.Exit）。
- (NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication *)sender {
    wboneOnQuit(); // 内部 os.Exit(0)，不会返回
    return NSTerminateCancel;
}
@end

void wbCocoaRun(void) {
    @autoreleasepool {
        NSApplication *app = [NSApplication sharedApplication];
        [app setActivationPolicy:NSApplicationActivationPolicyRegular];
        WBAppDelegate *delegate = [[WBAppDelegate alloc] init];
        [app setDelegate:delegate];

        // 最小菜单栏：应用菜单里「显示窗口 Cmd+0」「退出 Cmd+Q」。
        NSMenu *menubar = [[NSMenu alloc] init];
        NSMenuItem *appMenuItem = [[NSMenuItem alloc] init];
        [menubar addItem:appMenuItem];

        NSMenu *appMenu = [[NSMenu alloc] initWithTitle:@"WorkBuddy 管家"];
        NSMenuItem *show = [[NSMenuItem alloc] initWithTitle:@"显示窗口"
                                                      action:@selector(wbShowWindow:)
                                               keyEquivalent:@"0"];
        [show setTarget:delegate];
        [appMenu addItem:show];
        [appMenu addItem:[NSMenuItem separatorItem]];
        NSMenuItem *quit = [[NSMenuItem alloc] initWithTitle:@"退出 WorkBuddy 管家"
                                                      action:@selector(wbQuitNow:)
                                               keyEquivalent:@"q"];
        [quit setTarget:delegate];
        [appMenu addItem:quit];
        [appMenuItem setSubmenu:appMenu];

        [app setMainMenu:menubar];
        [app run];
    }
}
