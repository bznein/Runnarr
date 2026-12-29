package app

import (
	"testing"
	"time"
)

func TestParseWeeklyTabDate(t *testing.T) {
	want := time.Date(2027, time.January, 3, 12, 0, 0, 0, time.UTC)
	for _, title := range []string{"03-01", "3-1", "WE 03-01", "  we  3-1  ", "W/E 03-01", "  w/e  3-1  "} {
		if got, ok := parseWeeklyTabDate(title, 2027); !ok || !got.Equal(want) {
			t.Errorf("parseWeeklyTabDate(%q) = %v, %v, want %v", title, got, ok, want)
		}
	}
	for _, title := range []string{
		"Notes", "Plan 03-01", "WE", "WE 29-02", "WE 03-01 copy",
		"W//E 03-01", "W/E 31-04", "W/E 03-01 copy",
	} {
		if got, ok := parseWeeklyTabDate(title, 2027); ok {
			t.Errorf("parseWeeklyTabDate(%q) = %v, want invalid", title, got)
		}
	}
}

func TestWeekEndingTabSpansNewYearAndPreservesWritebackTitle(t *testing.T) {
	tab := googleSheetTab{
		ID:    "weekly",
		Title: "W/E 03-01",
		Values: [][]string{
			{"", "Mon", "Tues", "Wed", "Thurs", "Fri", "Sat", "Sun"},
			{"", "Easy run", "", "", "", "", "", "Long run"},
		},
	}
	weekEnd, ok := parseWeeklyTabDate(tab.Title, 2027)
	if !ok {
		t.Fatalf("skipped weekly tab %q", tab.Title)
	}
	plans := plannedActivitiesFromTab("workbook", tab, weekEnd)
	if len(plans) != 2 {
		t.Fatalf("got %d plans, want 2", len(plans))
	}
	for i, want := range []string{"2026-12-28", "2027-01-03"} {
		if got := plans[i].PlannedDate.Format(time.DateOnly); got != want {
			t.Errorf("planned date for %s = %s, want %s", plans[i].PlanCell, got, want)
		}
	}
	updates := summaryUpdatesForActivity(plans[1], Activity{DistanceM: 10000}, trainingSheetElevation{})
	if len(updates) != 1 || updates[0].Range != "'W/E 03-01'!H3" {
		t.Errorf("unexpected Sunday summary updates: %+v", updates)
	}
}

func TestPlannedActivitiesFromTabKeepsWorkbookScopedSourceIDs(t *testing.T) {
	tab := googleSheetTab{
		ID:                       "week-tab",
		Title:                    "5-7",
		PlanCellBackgroundColors: map[int]string{1: "#ffffff", 2: "#674ea7"},
		Values: [][]string{
			{"", "Mon", "Tue"},
			{"", "Easy run", "Intervals"},
		},
	}
	weekEnd := time.Date(2026, time.July, 5, 12, 0, 0, 0, time.UTC)

	oldWorkbook := plannedActivitiesFromTab("old-workbook", tab, weekEnd)
	newWorkbook := plannedActivitiesFromTab("new-workbook", tab, weekEnd)
	if len(oldWorkbook) != 2 || len(newWorkbook) != 2 {
		t.Fatalf("planned activities = %d/%d, want two activities per workbook", len(oldWorkbook), len(newWorkbook))
	}
	if oldWorkbook[0].SourceID == newWorkbook[0].SourceID {
		t.Fatalf("source ID = %q, want workbook-specific IDs to remain distinct", oldWorkbook[0].SourceID)
	}
	if oldWorkbook[0].WorkbookID != "old-workbook" || newWorkbook[0].WorkbookID != "new-workbook" {
		t.Fatalf("workbook IDs = %q/%q, want old/new workbook IDs", oldWorkbook[0].WorkbookID, newWorkbook[0].WorkbookID)
	}
	if oldWorkbook[0].Raw["planCellBackgroundColor"] != "#ffffff" || oldWorkbook[1].Raw["planCellBackgroundColor"] != "#674ea7" {
		t.Fatalf("plan cell colors = %#v/%#v", oldWorkbook[0].Raw["planCellBackgroundColor"], oldWorkbook[1].Raw["planCellBackgroundColor"])
	}
}

func TestApplyPlanCellBackgroundColorsStoresDefaultWhiteAndEffectiveFill(t *testing.T) {
	tabs := []googleSheetTab{{ID: "123", Title: "5-7"}}
	response := googleSheetPreviewResponse{Sheets: []googleSheetPreviewResponseSheet{{
		Properties: struct {
			SheetID int    `json:"sheetId"`
			Title   string `json:"title"`
		}{SheetID: 123, Title: "5-7"},
		Data: []googleGridData{{
			StartRow:    1,
			StartColumn: 1,
			RowData: []googleRowData{{Values: []googleGridCell{
				{EffectiveFormat: googleCellFormat{BackgroundColor: &googleColor{Red: 0.4, Green: 0.3, Blue: 0.65, Alpha: 0.25}}},
				{},
			}}},
		}},
	}}}

	applyPlanCellBackgroundColors(tabs, response)
	if got := tabs[0].PlanCellBackgroundColors[1]; got != "#664da6" {
		t.Fatalf("purple background = %q, want #664da6", got)
	}
	if got := tabs[0].PlanCellBackgroundColors[2]; got != "#ffffff" {
		t.Fatalf("default background = %q, want #ffffff", got)
	}
	if len(tabs[0].PlanCellBackgroundColors) != 7 {
		t.Fatalf("background count = %d, want 7", len(tabs[0].PlanCellBackgroundColors))
	}
}

func TestTrainingSheetPlanYearBoundsAreScopedToOneYear(t *testing.T) {
	start, end := trainingSheetPlanYearBounds(2026)

	if !start.Equal(time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("start = %v, want start of 2026", start)
	}
	if !end.Equal(time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("end = %v, want start of 2027", end)
	}
}

func TestPlannedActivityStatusAfterUnmatchPreservesSupersededWorkbook(t *testing.T) {
	tests := []struct {
		name       string
		source     string
		workbookID string
		currentID  string
		wantStatus string
	}{
		{name: "replaced training workbook", source: trainingSheetProvider, workbookID: "old", currentID: "new", wantStatus: plannedActivityStatusSuperseded},
		{name: "current training workbook", source: trainingSheetProvider, workbookID: "current", currentID: "current", wantStatus: plannedActivityStatusPending},
		{name: "unknown current workbook", source: trainingSheetProvider, workbookID: "old", currentID: "", wantStatus: plannedActivityStatusPending},
		{name: "other planned source", source: "other", workbookID: "old", currentID: "new", wantStatus: plannedActivityStatusPending},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := plannedActivityStatusAfterUnmatch(tt.source, tt.workbookID, tt.currentID); got != tt.wantStatus {
				t.Fatalf("status = %q, want %q", got, tt.wantStatus)
			}
		})
	}
}
