#import "panel_internal.h"

static int writePNG(AshorePanel *panel, NSString *path) {
	NSRect frame = panel.frame;
	if (frame.size.width < 1) {
		frame.size.width = kWidth;
	}
	if (frame.size.height < 1) {
		frame.size.height = 80;
	}
	panel.frame = frame;
	// NSGlassEffectView does not composite its contentView in offscreen
	// bitmap snapshots, so hoist panel.inner onto a backdrop layer for preview.
	BOOL dark = isDark(panel.appearance);
	panel.material.hidden = YES;
	panel.inner.frame = panel.bounds;
	panel.inner.wantsLayer = YES;
	panel.inner.layer.backgroundColor = (dark
		? [NSColor colorWithWhite:0.11 alpha:1.0]
		: [NSColor colorWithWhite:0.95 alpha:1.0]).CGColor;
	[panel addSubview:panel.inner];

	NSWindow *win = [[NSWindow alloc] initWithContentRect:frame
						     styleMask:NSWindowStyleMaskBorderless
						       backing:NSBackingStoreBuffered
							 defer:YES];
	win.releasedWhenClosed = NO;
	win.appearance = panel.appearance;
	[win setContentView:panel];
	[panel layoutSubtreeIfNeeded];
	NSBitmapImageRep *rep = [panel bitmapImageRepForCachingDisplayInRect:panel.bounds];
	if (rep == nil) {
		return 0;
	}
	[panel cacheDisplayInRect:panel.bounds toBitmapImageRep:rep];
	NSData *png = [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
	return [png writeToFile:path atomically:YES] ? 1 : 0;
}

int AshoreMenuRenderPNG(const char *json, const char *path, int dark) {
	return AshoreMenuRenderTabPNG(json, NULL, path, dark, 0);
}

int AshoreMenuRenderTabPNG(const char *dockerJson, const char *k8sJson, const char *path, int dark, int k8sTab) {
	if (path == NULL) {
		return 0;
	}
	@autoreleasepool {
		NSString *pathStr = [NSString stringWithUTF8String:path];
		if (pathStr == nil) {
			return 0;
		}
		ashoreEnsureApp();
		AshorePanel *panel = [[AshorePanel alloc] initWithFrame:NSMakeRect(0, 0, kWidth, 80)];
		panel.appearance = [NSAppearance appearanceNamed:dark ? NSAppearanceNameDarkAqua : NSAppearanceNameAqua];
		if (dockerJson != NULL) {
			NSString *ds = [NSString stringWithUTF8String:dockerJson];
			if (ds != nil) {
				[panel applyJSONString:ds];
			}
		}
		if (k8sJson != NULL) {
			NSString *ks = [NSString stringWithUTF8String:k8sJson];
			if (ks != nil) {
				[panel applyK8sPanelJSONString:ks];
			}
		}
		[panel selectTab:(k8sTab ? AshoreTabK8s : AshoreTabDocker) byUser:YES];
		return writePNG(panel, pathStr);
	}
}

int AshoreMenuRenderBarPNG(const char *json, const char *path) {
	if (json == NULL || path == NULL) {
		return 0;
	}
	@autoreleasepool {
		NSString *jsonStr = [NSString stringWithUTF8String:json];
		NSString *pathStr = [NSString stringWithUTF8String:path];
		if (jsonStr == nil || pathStr == nil) {
			return 0;
		}
		ashoreEnsureApp();
		AshorePanel *panel = [[AshorePanel alloc] initWithFrame:NSZeroRect];
		[panel applyJSONString:jsonStr];
		NSImage *image = [panel barImage];
		NSRect rect = NSMakeRect(0, 0, image.size.width, image.size.height);
		NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL
									    pixelsWide:(NSInteger)rect.size.width * 2
									    pixelsHigh:(NSInteger)rect.size.height * 2
									 bitsPerSample:8
								       samplesPerPixel:4
									      hasAlpha:YES
									      isPlanar:NO
									colorSpaceName:NSDeviceRGBColorSpace
									   bytesPerRow:0
									  bitsPerPixel:0];
		if (rep == nil) {
			return 0;
		}
		rep.size = rect.size;
		NSGraphicsContext *ctx = [NSGraphicsContext graphicsContextWithBitmapImageRep:rep];
		if (ctx == nil) {
			return 0;
		}
		[NSGraphicsContext saveGraphicsState];
		[NSGraphicsContext setCurrentContext:ctx];
		[[NSColor whiteColor] setFill];
		NSRectFill(rect);
		[image drawInRect:rect];
		[NSGraphicsContext restoreGraphicsState];
		NSData *png = [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
		return [png writeToFile:pathStr atomically:YES] ? 1 : 0;
	}
}
