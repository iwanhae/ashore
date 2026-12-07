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
		AshorePanel *panel = [[AshorePanel alloc] initWithFrame:NSMakeRect(0, 0, kWidth, 80)];
		panel.appearance = [NSAppearance appearanceNamed:dark ? NSAppearanceNameDarkAqua : NSAppearanceNameAqua];
		[panel applyJSONString:jsonStr];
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
