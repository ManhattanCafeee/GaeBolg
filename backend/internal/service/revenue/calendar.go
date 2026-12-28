package revenue

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

const dateLayout = "2006-01-02"

var (
	shanghaiLoc = loadShanghai()
	dec100      = decimal.NewFromInt(100)
)

func loadShanghai() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}

// ShanghaiLocation returns the canonical business timezone (Asia/Shanghai).
func ShanghaiLocation() *time.Location {
	return shanghaiLoc
}

// ParseDate parses a YYYY-MM-DD calendar date in Asia/Shanghai.
func ParseDate(s string) (time.Time, error) {
	trimmed := strings.TrimSpace(s)
	if len(trimmed) != len(dateLayout) {
		return time.Time{}, fmt.Errorf("%w: invalid date %q: expected YYYY-MM-DD", ErrInvalidInput, s)
	}
	t, err := time.ParseInLocation(dateLayout, trimmed, shanghaiLoc)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: invalid date %q: %w", ErrInvalidInput, s, err)
	}
	return t, nil
}

// DateRange returns every inclusive YYYY-MM-DD calendar date in [startDate, endDate].
func DateRange(startDate, endDate string) ([]string, error) {
	st, err := ParseDate(startDate)
	if err != nil {
		return nil, err
	}
	ed, err := ParseDate(endDate)
	if err != nil {
		return nil, err
	}
	if ed.Before(st) {
		return nil, fmt.Errorf("%w: end_date %s must be on or after start_date %s", ErrInvalidInput, endDate, startDate)
	}
	var out []string
	for cur := st; !cur.After(ed); cur = cur.AddDate(0, 0, 1) {
		out = append(out, cur.Format(dateLayout))
	}
	return out, nil
}

// ResolveFilter validates and normalizes Filter, computing default equal-length compare period when omitted.
func ResolveFilter(f Filter) (*ResolvedFilter, error) {
	st, err := ParseDate(f.StartDate)
	if err != nil {
		return nil, fmt.Errorf("start_date: %w", err)
	}
	ed, err := ParseDate(f.EndDate)
	if err != nil {
		return nil, fmt.Errorf("end_date: %w", err)
	}
	if ed.Before(st) {
		return nil, fmt.Errorf("%w: end_date (%s) must be on or after start_date (%s)", ErrInvalidInput, f.EndDate, f.StartDate)
	}
	curDates, err := DateRange(st.Format(dateLayout), ed.Format(dateLayout))
	if err != nil {
		return nil, err
	}
	if len(curDates) > MaxRangeDays {
		return nil, fmt.Errorf("%w: date range spans %d days, exceeding maximum %d days", ErrInvalidInput, len(curDates), MaxRangeDays)
	}

	cStartStr := strings.TrimSpace(f.CompareStart)
	cEndStr := strings.TrimSpace(f.CompareEnd)
	var cmpSt, cmpEd time.Time
	switch {
	case cStartStr == "" && cEndStr == "":
		cmpEd = st.AddDate(0, 0, -1)
		cmpSt = cmpEd.AddDate(0, 0, -(len(curDates) - 1))
	case cStartStr != "" && cEndStr != "":
		cmpSt, err = ParseDate(cStartStr)
		if err != nil {
			return nil, fmt.Errorf("compare_start: %w", err)
		}
		cmpEd, err = ParseDate(cEndStr)
		if err != nil {
			return nil, fmt.Errorf("compare_end: %w", err)
		}
		if cmpEd.Before(cmpSt) {
			return nil, fmt.Errorf("%w: compare_end (%s) must be on or after compare_start (%s)", ErrInvalidInput, cEndStr, cStartStr)
		}
	default:
		return nil, fmt.Errorf("%w: compare_start and compare_end must either both be set or both be omitted", ErrInvalidInput)
	}

	cmpDates, err := DateRange(cmpSt.Format(dateLayout), cmpEd.Format(dateLayout))
	if err != nil {
		return nil, err
	}
	if len(cmpDates) > MaxRangeDays {
		return nil, fmt.Errorf("%w: compare date range spans %d days, exceeding maximum %d days", ErrInvalidInput, len(cmpDates), MaxRangeDays)
	}

	stage := strings.ToLower(strings.TrimSpace(f.Stage))
	if stage == "" {
		stage = StageAll
	}
	if stage != StageAll && stage != StageBefore && stage != StageAfter {
		return nil, fmt.Errorf("%w: invalid stage %q: want all | before | after", ErrInvalidInput, f.Stage)
	}

	var resolvedGroups []string
	for _, raw := range cleanStringSlice(f.Groups) {
		g := strings.ToLower(raw)
		switch g {
		case "all", GroupAmount, GroupFreight, GroupTrade, GroupFulfill:
			resolvedGroups = append(resolvedGroups, g)
		default:
			return nil, fmt.Errorf("%w: invalid group %q: want amount | freight | trade | fulfill | all", ErrInvalidInput, raw)
		}
	}

	return &ResolvedFilter{
		StartDate:    st.Format(dateLayout),
		EndDate:      ed.Format(dateLayout),
		CompareStart: cmpSt.Format(dateLayout),
		CompareEnd:   cmpEd.Format(dateLayout),
		CurrentDates: curDates,
		CompareDates: cmpDates,
		LengthDiff:   len(curDates) != len(cmpDates),
		Stage:        stage,
		Channels:     cleanStringSlice(f.Channels),
		Modules:      cleanStringSlice(f.Modules),
		IPs:          cleanStringSlice(f.IPs),
		Categories:   cleanStringSlice(f.Categories),
		Groups:       resolvedGroups,
		CleanMode:    f.CleanMode,
	}, nil
}

func cleanStringSlice(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		v := strings.TrimSpace(s)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

// DaysInMonth returns the number of calendar days in a YYYY-MM month.
func DaysInMonth(yyyyMM string) (int, error) {
	t, err := time.ParseInLocation("2006-01", strings.TrimSpace(yyyyMM), shanghaiLoc)
	if err != nil {
		return 0, fmt.Errorf("%w: invalid month %q: %w", ErrInvalidInput, yyyyMM, err)
	}
	nextMonth := t.AddDate(0, 1, 0)
	return nextMonth.AddDate(0, 0, -1).Day(), nil
}

// MonthEndDate returns YYYY-MM-DD for the last day of a YYYY-MM month.
func MonthEndDate(yyyyMM string) (string, error) {
	days, err := DaysInMonth(yyyyMM)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s-%02d", strings.TrimSpace(yyyyMM), days), nil
}

// TargetIndex indexes monthly targets by (month, channel).
type TargetIndex struct {
	byMonthChannel map[string]decimal.Decimal
	channels       []string
	months         []string
}

// BuildTargetIndex builds a lookup table from MonthlyTargetRow records.
func BuildTargetIndex(rows []MonthlyTargetRow) *TargetIndex {
	idx := &TargetIndex{
		byMonthChannel: make(map[string]decimal.Decimal, len(rows)),
	}
	chSet := make(map[string]struct{})
	mSet := make(map[string]struct{})
	for _, r := range rows {
		if r.Month == "" || r.Channel == "" {
			continue
		}
		key := r.Month + "|" + r.Channel
		idx.byMonthChannel[key] = r.TargetAmount
		chSet[r.Channel] = struct{}{}
		mSet[r.Month] = struct{}{}
	}
	for ch := range chSet {
		idx.channels = append(idx.channels, ch)
	}
	sort.Strings(idx.channels)
	for m := range mSet {
		idx.months = append(idx.months, m)
	}
	sort.Strings(idx.months)
	return idx
}

// DailyTargetRaw returns the unrounded daily prorated target for (date, channel).
func (idx *TargetIndex) DailyTargetRaw(date, channel string) decimal.Decimal {
	if idx == nil || len(date) < 7 {
		return decimal.Zero
	}
	month := date[:7]
	monthly, ok := idx.byMonthChannel[month+"|"+channel]
	if !ok || !monthly.IsPositive() {
		return decimal.Zero
	}
	days, err := DaysInMonth(month)
	if err != nil || days <= 0 {
		return decimal.Zero
	}
	return monthly.Div(decimal.NewFromInt(int64(days)))
}

// ProrateTarget sums daily prorated targets over every calendar date in dates for the selected channels.
// If channels is empty, all channels present in TargetIndex are included.
func (idx *TargetIndex) ProrateTarget(dates []string, channels []string) decimal.Decimal {
	if idx == nil || len(dates) == 0 {
		return decimal.Zero
	}
	chs := channels
	if len(chs) == 0 {
		chs = idx.channels
	}
	sum := decimal.Zero
	for _, d := range dates {
		for _, ch := range chs {
			sum = sum.Add(idx.DailyTargetRaw(d, ch))
		}
	}
	return sum.Round(2)
}

// DailyTargetsSeries returns the unrounded daily prorated target for each date across channels.
func (idx *TargetIndex) DailyTargetsSeries(dates []string, channels []string) []decimal.Decimal {
	out := make([]decimal.Decimal, len(dates))
	if idx == nil || len(dates) == 0 {
		return out
	}
	chs := channels
	if len(chs) == 0 {
		chs = idx.channels
	}
	for i, d := range dates {
		daySum := decimal.Zero
		for _, ch := range chs {
			daySum = daySum.Add(idx.DailyTargetRaw(d, ch))
		}
		out[i] = daySum
	}
	return out
}

// CompletedMonths returns sorted YYYY-MM months present in TargetIndex whose calendar end date <= endDate.
func (idx *TargetIndex) CompletedMonths(endDate string) []string {
	if idx == nil {
		return nil
	}
	var out []string
	for _, m := range idx.months {
		last, err := MonthEndDate(m)
		if err != nil {
			continue
		}
		if last <= endDate {
			out = append(out, m)
		}
	}
	return out
}

// SettlementIndex indexes complete parsed monthly platform service fees and actual freight costs by (month, channel),
// summing across sellers in the same channel/month ONLY when all sellers for that (month, channel)
// have bill_status=="parsed" and a non-nil value.
type SettlementIndex struct {
	byMonthChannel        map[string]decimal.Decimal
	freightByMonthChannel map[string]decimal.Decimal
}

// BuildSettlementIndex builds a lookup table from MonthlySettlementRow records.
// If any seller row for a given (month, channel) is incomplete (not "parsed" or nil fee),
// that (month, channel) is omitted so the engine falls back to the estimated fee instead of
// presenting a partial sum as settled.
func BuildSettlementIndex(rows []MonthlySettlementRow) *SettlementIndex {
	idx := &SettlementIndex{
		byMonthChannel:        make(map[string]decimal.Decimal),
		freightByMonthChannel: make(map[string]decimal.Decimal),
	}
	sums := make(map[string]decimal.Decimal)
	hasParsed := make(map[string]bool)
	incomplete := make(map[string]bool)

	freightSums := make(map[string]decimal.Decimal)
	hasFreight := make(map[string]bool)
	freightIncomplete := make(map[string]bool)

	for _, r := range rows {
		if r.Month == "" || r.Channel == "" {
			continue
		}
		key := r.Month + "|" + r.Channel
		if r.BillStatus != "parsed" || r.ServiceFeeActual == nil {
			incomplete[key] = true
		} else {
			hasParsed[key] = true
			sums[key] = sums[key].Add(*r.ServiceFeeActual)
		}
		if r.BillStatus != "parsed" || r.FreightCostActual == nil {
			freightIncomplete[key] = true
		} else {
			hasFreight[key] = true
			freightSums[key] = freightSums[key].Add(*r.FreightCostActual)
		}
	}
	for key, sum := range sums {
		if hasParsed[key] && !incomplete[key] {
			idx.byMonthChannel[key] = sum
		}
	}
	for key, sum := range freightSums {
		if hasFreight[key] && !freightIncomplete[key] {
			idx.freightByMonthChannel[key] = sum
		}
	}
	return idx
}

// DailyActualFreightCost returns the daily prorated actual freight cost for (date, channel) if a complete monthly record exists.
func (idx *SettlementIndex) DailyActualFreightCost(date, channel string) (decimal.Decimal, bool) {
	if idx == nil || len(date) < 7 {
		return decimal.Zero, false
	}
	month := date[:7]
	monthly, ok := idx.freightByMonthChannel[month+"|"+channel]
	if !ok {
		return decimal.Zero, false
	}
	days, err := DaysInMonth(month)
	if err != nil || days <= 0 {
		return decimal.Zero, false
	}
	return monthly.Div(decimal.NewFromInt(int64(days))), true
}

// ChannelsWithActualInRange returns the sorted set of channels that have at least one
// complete settled month overlapping dates.
func (idx *SettlementIndex) ChannelsWithActualInRange(dates []string) []string {
	if idx == nil || len(idx.byMonthChannel) == 0 || len(dates) == 0 {
		return nil
	}
	monthSet := make(map[string]struct{})
	for _, d := range dates {
		if len(d) >= 7 {
			monthSet[d[:7]] = struct{}{}
		}
	}
	chSet := make(map[string]struct{})
	for k := range idx.byMonthChannel {
		if len(k) > 8 && k[7] == '|' {
			m := k[:7]
			ch := k[8:]
			if _, ok := monthSet[m]; ok {
				chSet[ch] = struct{}{}
			}
		}
	}
	out := make([]string, 0, len(chSet))
	for ch := range chSet {
		out = append(out, ch)
	}
	sort.Strings(out)
	return out
}

// DailyActualFee returns the daily prorated settled service fee for (date, channel) if a parsed bill exists.
func (idx *SettlementIndex) DailyActualFee(date, channel string) (decimal.Decimal, bool) {
	if idx == nil || len(date) < 7 {
		return decimal.Zero, false
	}
	month := date[:7]
	monthly, ok := idx.byMonthChannel[month+"|"+channel]
	if !ok {
		return decimal.Zero, false
	}
	days, err := DaysInMonth(month)
	if err != nil || days <= 0 {
		return decimal.Zero, false
	}
	return monthly.Div(decimal.NewFromInt(int64(days))), true
}

// --- Decimal Helpers ---

func DecPtr(d decimal.Decimal) *decimal.Decimal {
	cp := d
	return &cp
}

func SafeDiv(num, den decimal.Decimal) (decimal.Decimal, bool) {
	if den.IsZero() {
		return decimal.Zero, false
	}
	return num.Div(den), true
}

func ChangeRate(cur, prev decimal.Decimal) *decimal.Decimal {
	if prev.IsZero() {
		return nil
	}
	return DecPtr(cur.Sub(prev).Div(prev).Round(4))
}

func PercentPointDiff(cur, prev decimal.Decimal) *decimal.Decimal {
	return DecPtr(cur.Sub(prev).Mul(dec100).Round(2))
}
