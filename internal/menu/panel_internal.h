#pragma once

#import <Cocoa/Cocoa.h>
#import "panel.h"

static const CGFloat kWidth = 360;
static const CGFloat kPad = 16;
static const CGFloat kGap = 12;
static const CGFloat kCol = (kWidth - 2 * kPad - 2 * kGap) / 3.0;
static const CGFloat kHeader = 22;
static const CGFloat kAfterHeader = 12;
static const CGFloat kEmptyState = 36;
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
static const CGFloat kPodRow = 56;
static const CGFloat kServiceHeaderRow = 20;
static const CGFloat kServiceRow = 24;
static const CGFloat kServiceSectionGap = 8;
static const CGFloat kSystemToggleRow = 28;
static const CGFloat kEmptyWorkloadsRow = 22;
// The rows viewport never grows past this; extra rows scroll.
static const CGFloat kRowsMax = 400;

typedef NS_ENUM(NSInteger, AshoreTab) {
	AshoreTabDocker = 0,
	AshoreTabK8s = 1,
};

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
CGFloat podsContentHeight(NSDictionary *k8sModel, BOOL showSystem);
CGFloat podsAreaHeight(NSDictionary *k8sModel, BOOL showSystem);
CGFloat panelHeightForTab(NSDictionary *dockerModel, NSDictionary *k8sModel, AshoreTab tab, BOOL showSystem);
CGFloat panelHeight(NSDictionary *model);

// AshoreRowsView draws every Docker container row inside the scroll area.
@interface AshoreRowsView : NSView
@property(strong) NSArray *rows;
@end

// AshorePodsView draws exposed Kubernetes services, pod rows, and a collapsible kube-system toggle.
@interface AshorePodsView : NSView
@property(strong) NSArray *services;
@property(assign) BOOL netEnabled;
@property(strong) NSArray *pods;
@property(assign) BOOL showSystem;
@property(copy) void (^onToggleSystem)(void);
@end

// Plain flipped container so subviews can use top-based frames inside glass.
@interface AshoreFlippedView : NSView
@end

// AshoreChromeView draws the header, tab switcher, empty/starting states,
// error banner, and aggregate charts.
@interface AshoreChromeView : NSView
@property(strong) NSDictionary *model;
@property(strong) NSDictionary *k8sModel;
@property(assign) AshoreTab activeTab;
@property(copy) void (^onSelectTab)(AshoreTab tab);
@end

@interface AshorePanel : NSView
@property(strong) NSDictionary *model;
@property(strong) NSDictionary *k8sModel;
@property(assign) AshoreTab activeTab;
@property(assign) BOOL userSelectedTab;
@property(assign) BOOL showSystemPods;
@property(strong) NSGlassEffectView *material;
@property(strong) AshoreFlippedView *inner;
@property(strong) AshoreChromeView *chrome;
@property(strong) NSScrollView *scroll;
@property(strong) AshoreRowsView *rowsView;
@property(strong) AshorePodsView *podsView;
- (void)applyJSONString:(NSString *)json;
- (void)applyK8sPanelJSONString:(NSString *)json;
- (void)selectTab:(AshoreTab)tab byUser:(BOOL)byUser;
- (void)autoSelectTabIfNeeded;
- (void)relayout;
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
