#pragma once

#import <Cocoa/Cocoa.h>
#import "panel.h"

static const CGFloat kWidth = 360;
static const CGFloat kPad = 16;
static const CGFloat kGap = 12;
static const CGFloat kCol = (kWidth - 2 * kPad - 2 * kGap) / 3.0;
static const CGFloat kHeader = 18;
static const CGFloat kAfterHeader = 12;
static const CGFloat kErrorGap = 10;
static const CGFloat kErrorPadX = 10;
static const CGFloat kErrorPadY = 8;
static const CGFloat kErrorLineHeight = 14;
static const CGFloat kErrorHintGap = 4;
static const CGFloat kErrorHintHeight = 13;
static const CGFloat kValue = 15;
static const CGFloat kLabel = 13;
static const CGFloat kChart = 32;
static const CGFloat kAxis = 16;
static const CGFloat kAgg = kValue * 2 + kLabel + 6 + kChart + kAxis;
static const CGFloat kRowName = 16;
static const CGFloat kRowValues = 28;
static const CGFloat kRowChart = 18;
static const CGFloat kRowGap = 10;
static const CGFloat kRow = kRowName + kRowValues + kRowChart + kRowGap;
// The rows viewport never grows past this; extra rows scroll.
static const CGFloat kRowsMax = 400;

BOOL isDark(NSAppearance *appearance);

NSColor *cpuColor(void);
NSColor *memColor(void);
NSColor *rxColor(void);
NSColor *txColor(void);

double chartMax(double m);
double arrayMax(NSArray *hist);
void drawSeries(NSArray *hist, NSRect rect, NSColor *color, double maxv, BOOL yUp, CGFloat fillAlpha, CGFloat lineWidth);
void drawText(NSString *s, NSRect rect, NSFont *font, NSColor *color, NSTextAlignment align);
NSString *arrow(NSString *prefix, NSString *value);
CGFloat colX(int i);
NSString *portBadge(NSArray *ports);
void drawAshoreMark(NSRect rect, BOOL live, BOOL alert);
void drawTrack(NSRect rect, NSColor *color, CGFloat alpha);
NSString *modelError(NSDictionary *model);
CGFloat errorMessageHeight(NSString *msg);
CGFloat errorBannerHeight(NSDictionary *model);
CGFloat errorSectionHeight(NSDictionary *model);
NSRect errorBannerRect(NSDictionary *model);
CGFloat rowsContentHeight(NSDictionary *model);
CGFloat rowsAreaHeight(NSDictionary *model);
CGFloat panelHeight(NSDictionary *model);

// AshoreRowsView draws every container row inside the scroll area.
@interface AshoreRowsView : NSView
@property(strong) NSArray *rows;
@end

// Plain flipped container so subviews can use top-based frames inside glass.
@interface AshoreFlippedView : NSView
@end

// AshoreChromeView draws the header, the status dot, and the aggregate charts.
// It sits on the material above the scrolled rows.
@interface AshoreChromeView : NSView
@property(strong) NSDictionary *model;
@end

@interface AshorePanel : NSView
@property(strong) NSDictionary *model;
@property(strong) NSGlassEffectView *material;
@property(strong) AshoreFlippedView *inner;
@property(strong) AshoreChromeView *chrome;
@property(strong) NSScrollView *scroll;
@property(strong) AshoreRowsView *rowsView;
- (void)applyJSONString:(NSString *)json;
- (void)startStop:(id)sender;
- (void)restart:(id)sender;
- (void)quit:(id)sender;
- (NSImage *)barImage;
@end

extern AshorePanel *gPanel;
extern NSStatusItem *gItem;
extern NSPanel *gWindow;

void ashoreEnsureApp(void);
void ashoreClosePanel(void);
void ashorePlaceWindow(void);
void ashoreShowPanel(void);
void ashoreBeginPopupMenu(void);
void ashoreEndPopupMenu(void);
void ashoreShowContextMenu(void);
void ashoreWatchStatusItemRightClicks(void);
void ashoreWatchPowerNotifications(void);
