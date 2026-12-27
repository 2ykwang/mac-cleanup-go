package tui

import (
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/progress"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"

	"github.com/2ykwang/mac-cleanup-go/internal/cleaner"
	"github.com/2ykwang/mac-cleanup-go/internal/styles"
	"github.com/2ykwang/mac-cleanup-go/internal/target"
	"github.com/2ykwang/mac-cleanup-go/internal/types"
	"github.com/2ykwang/mac-cleanup-go/internal/userconfig"
)

type themeState struct {
	styles styles.Styles
}

type configState struct {
	config            *types.Config
	registry          *target.Registry
	cleanService      *cleaner.CleanService
	hasFullDiskAccess bool
	userConfig        *userconfig.UserConfig
	err               error
}

type dataState struct {
	results   []*types.ScanResult
	resultMap map[string]*types.ScanResult
}

type selectionState struct {
	selected      map[string]bool
	selectedOrder []string
	excluded      map[string]map[string]bool // categoryID -> itemPath -> excluded
	cursor        int
	cursorTouched bool // the user moved the cursor or selected a row
}

type layoutState struct {
	view          View
	width         int
	height        int
	scroll        int
	statusMessage string
	help          help.Model
	showHelp      bool
	helpScroll    int
	showHint      bool // list view only — set on enter w/o selection, dismissed by esc
}

type scanState struct {
	scanID            int // current scan; answers from an earlier one are ignored
	scanCompleted     int
	scanTotal         int
	scanUnchecked     int // targets whose availability check is still running
	scanning          bool
	spinner           spinner.Model
	scanDoneIDs       map[string]bool
	scanErrors        []scanErrorInfo
	dockerUnreachable bool // docker installed but its daemon did not respond
}

type previewState struct {
	previewCatID     string
	previewItemIndex int
	previewScroll    int
	previewCollapsed map[string]bool
	drillDownStack   []drillDownState
	lastReadID       int
	sortOrder        types.SortOrder
	guideCategory    *types.Category
	guidePathIndex   int
}

type confirmChoice int

const (
	confirmCancel confirmChoice = iota
	confirmDelete
)

type confirmState struct {
	confirmChoice confirmChoice
	confirmScroll int
}

type filterStateData struct {
	filterState FilterState
	filterText  string
	filterInput textinput.Model
}

type cleaningState struct {
	cleaningCategory    string
	cleaningItem        string
	cleaningCurrent     int
	cleaningTotal       int
	cleaningCompleted   []cleanedCategory
	cleaningProgress    progress.Model
	cleanProgressChan   chan cleanProgressMsg
	cleanDoneChan       chan cleanDoneMsg
	cleanCategoryDoneCh chan cleanCategoryDoneMsg
	cleanItemDoneChan   chan cleanItemDoneMsg
	recentDeleted       *RingBuffer[DeletedItemEntry]
}

type reportState struct {
	report       *types.Report
	startTime    time.Time
	reportScroll int
	reportLines  []string
}

type versionState struct {
	currentVersion  string
	latestVersion   string
	updateAvailable bool
}
