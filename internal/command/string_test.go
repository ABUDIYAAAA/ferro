package command_test

import (
	"context"
	"math"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/ABUDIYAAAA/ferro/internal/command"
	"github.com/ABUDIYAAAA/ferro/internal/resp"
	"github.com/ABUDIYAAAA/ferro/internal/store"
)

func TestStringSetVariants(t *testing.T) {
	router := command.NewDefaultRouter(store.New())
	ctx := context.Background()

	// GET missing
	if got := router.Execute(ctx, []string{"GET", "foo"}); !reflect.DeepEqual(got, resp.NullBulkString()) {
		t.Fatalf("GET missing = %+v, want NullBulkString", got)
	}

	// SET GET on missing key returns null AND sets the key
	if got := router.Execute(ctx, []string{"SET", "foo", "bar", "GET"}); !reflect.DeepEqual(got, resp.NullBulkString()) {
		t.Fatalf("SET GET missing = %+v, want NullBulkString", got)
	}
	if got := router.Execute(ctx, []string{"GET", "foo"}); !reflect.DeepEqual(got, resp.BulkString("bar")) {
		t.Fatalf("GET foo = %+v, want bar", got)
	}

	// SET NX GET on existing key returns old value and does NOT overwrite
	if got := router.Execute(ctx, []string{"SET", "foo", "nope", "NX", "GET"}); !reflect.DeepEqual(got, resp.BulkString("bar")) {
		t.Fatalf("SET NX GET existing = %+v, want bar", got)
	}
	if got := router.Execute(ctx, []string{"GET", "foo"}); !reflect.DeepEqual(got, resp.BulkString("bar")) {
		t.Fatalf("GET foo after failed NX = %+v, want bar", got)
	}

	// SET XX GET on missing key returns null and does NOT create key
	if got := router.Execute(ctx, []string{"SET", "ghost", "val", "XX", "GET"}); !reflect.DeepEqual(got, resp.NullBulkString()) {
		t.Fatalf("SET XX GET missing = %+v, want NullBulkString", got)
	}
	if got := router.Execute(ctx, []string{"GET", "ghost"}); !reflect.DeepEqual(got, resp.NullBulkString()) {
		t.Fatalf("GET ghost = %+v, want NullBulkString", got)
	}

	// SET XX GET on existing key updates and returns old value
	if got := router.Execute(ctx, []string{"SET", "foo", "baz", "XX", "GET"}); !reflect.DeepEqual(got, resp.BulkString("bar")) {
		t.Fatalf("SET XX GET = %+v, want bar", got)
	}

	// SET EX + KEEPTTL preserves TTL; plain SET clears TTL
	if got := router.Execute(ctx, []string{"SET", "foo", "v2", "EX", "60"}); !reflect.DeepEqual(got, resp.OK) {
		t.Fatalf("SET EX = %+v, want OK", got)
	}
	if got := router.Execute(ctx, []string{"SET", "foo", "v3", "KEEPTTL"}); !reflect.DeepEqual(got, resp.OK) {
		t.Fatalf("SET KEEPTTL = %+v, want OK", got)
	}
	if ttl := router.Execute(ctx, []string{"TTL", "foo"}); ttl.Type != resp.TypeInteger || ttl.Int < 58 {
		t.Fatalf("TTL after KEEPTTL = %+v, want >= 58", ttl)
	}
	router.Execute(ctx, []string{"SET", "foo", "v4"})
	if got := router.Execute(ctx, []string{"TTL", "foo"}); !reflect.DeepEqual(got, resp.Integer(-1)) {
		t.Fatalf("TTL after plain SET = %+v, want -1", got)
	}

	// KEEPTTL on missing key creates persistent key
	if got := router.Execute(ctx, []string{"SET", "brandnew", "v", "KEEPTTL"}); !reflect.DeepEqual(got, resp.OK) {
		t.Fatalf("SET KEEPTTL new = %+v, want OK", got)
	}
	if got := router.Execute(ctx, []string{"TTL", "brandnew"}); !reflect.DeepEqual(got, resp.Integer(-1)) {
		t.Fatalf("TTL brandnew = %+v, want -1", got)
	}

	// EXAT / PXAT future and past
	futureSec := strconv.FormatInt(time.Now().Add(60*time.Second).Unix(), 10)
	if got := router.Execute(ctx, []string{"SET", "exat_k", "v", "EXAT", futureSec}); !reflect.DeepEqual(got, resp.OK) {
		t.Fatalf("SET EXAT = %+v, want OK", got)
	}
	if ttl := router.Execute(ctx, []string{"TTL", "exat_k"}); ttl.Type != resp.TypeInteger || ttl.Int < 58 {
		t.Fatalf("TTL exat_k = %+v, want >= 58", ttl)
	}
	if got := router.Execute(ctx, []string{"SET", "past_k", "v", "EXAT", "1"}); !reflect.DeepEqual(got, resp.OK) {
		t.Fatalf("SET EXAT past = %+v, want OK", got)
	}
	if got := router.Execute(ctx, []string{"GET", "past_k"}); !reflect.DeepEqual(got, resp.NullBulkString()) {
		t.Fatalf("GET past_k = %+v, want NullBulkString", got)
	}

	futureMs := strconv.FormatInt(time.Now().Add(60*time.Second).UnixMilli(), 10)
	if got := router.Execute(ctx, []string{"SET", "pxat_k", "v", "PXAT", futureMs}); !reflect.DeepEqual(got, resp.OK) {
		t.Fatalf("SET PXAT = %+v, want OK", got)
	}
	if ttl := router.Execute(ctx, []string{"TTL", "pxat_k"}); ttl.Type != resp.TypeInteger || ttl.Int < 58 {
		t.Fatalf("TTL pxat_k = %+v, want >= 58", ttl)
	}

	// Binary-safe and empty values
	bin := "\x00\r\n\xffhello"
	router.Execute(ctx, []string{"SET", "bin", bin})
	if got := router.Execute(ctx, []string{"GET", "bin"}); !reflect.DeepEqual(got, resp.BulkString(bin)) {
		t.Fatalf("GET bin = %+v, want %q", got, bin)
	}
	router.Execute(ctx, []string{"SET", "empty", ""})
	if got := router.Execute(ctx, []string{"GET", "empty"}); !reflect.DeepEqual(got, resp.BulkString("")) {
		t.Fatalf("GET empty = %+v, want empty BulkString", got)
	}

	// SETEX & PSETEX (valid & error cases)
	if got := router.Execute(ctx, []string{"SETEX", "s1", "30", "abc"}); !reflect.DeepEqual(got, resp.OK) {
		t.Fatalf("SETEX = %+v, want OK", got)
	}
	if got := router.Execute(ctx, []string{"PSETEX", "s2", "5000", "def"}); !reflect.DeepEqual(got, resp.OK) {
		t.Fatalf("PSETEX = %+v, want OK", got)
	}
	for _, bad := range [][]string{
		{"SETEX", "k", "0", "v"},
		{"SETEX", "k", "-5", "v"},
		{"SETEX", "k", "abc", "v"},
		{"PSETEX", "k", "0", "v"},
		{"PSETEX", "k", "-1", "v"},
		{"PSETEX", "k", "abc", "v"},
	} {
		if got := router.Execute(ctx, bad); got.Type != resp.TypeError {
			t.Errorf("%v = %+v, want error", bad, got)
		}
	}

	// SETNX on empty string key must still treat key as existing
	if got := router.Execute(ctx, []string{"SETNX", "empty_lock", ""}); !reflect.DeepEqual(got, resp.Integer(1)) {
		t.Fatalf("SETNX empty new = %+v, want 1", got)
	}
	if got := router.Execute(ctx, []string{"SETNX", "empty_lock", "x"}); !reflect.DeepEqual(got, resp.Integer(0)) {
		t.Fatalf("SETNX empty existing = %+v, want 0", got)
	}

	// Invalid SET option combinations
	for _, bad := range [][]string{
		{"SET", "k", "v", "NX", "XX"},
		{"SET", "k", "v", "XX", "NX"},
		{"SET", "k", "v", "EX", "10", "PX", "1000"},
		{"SET", "k", "v", "EX", "10", "KEEPTTL"},
		{"SET", "k", "v", "KEEPTTL", "EX", "10"},
		{"SET", "k", "v", "EX"},
		{"SET", "k", "v", "EX", "0"},
		{"SET", "k", "v", "PX", "-10"},
		{"SET", "k", "v", "EX", "notanint"},
		{"SET", "k", "v", "UNKNOWN"},
	} {
		if got := router.Execute(ctx, bad); got.Type != resp.TypeError {
			t.Errorf("%v = %+v, want error", bad, got)
		}
	}
}

func TestStringCounters(t *testing.T) {
	router := command.NewDefaultRouter(store.New())
	ctx := context.Background()

	// Missing keys initialize to 0
	if got := router.Execute(ctx, []string{"DECR", "neg"}); !reflect.DeepEqual(got, resp.Integer(-1)) {
		t.Fatalf("DECR missing = %+v, want -1", got)
	}
	if got := router.Execute(ctx, []string{"INCR", "c"}); !reflect.DeepEqual(got, resp.Integer(1)) {
		t.Fatalf("INCR = %+v, want 1", got)
	}
	if got := router.Execute(ctx, []string{"INCRBY", "c", "10"}); !reflect.DeepEqual(got, resp.Integer(11)) {
		t.Fatalf("INCRBY = %+v, want 11", got)
	}
	if got := router.Execute(ctx, []string{"DECR", "c"}); !reflect.DeepEqual(got, resp.Integer(10)) {
		t.Fatalf("DECR = %+v, want 10", got)
	}
	if got := router.Execute(ctx, []string{"DECRBY", "c", "15"}); !reflect.DeepEqual(got, resp.Integer(-5)) {
		t.Fatalf("DECRBY = %+v, want -5", got)
	}

	// INCR preserves existing TTL
	router.Execute(ctx, []string{"SET", "ttl_cnt", "5", "EX", "60"})
	if got := router.Execute(ctx, []string{"INCR", "ttl_cnt"}); !reflect.DeepEqual(got, resp.Integer(6)) {
		t.Fatalf("INCR ttl_cnt = %+v, want 6", got)
	}
	if ttl := router.Execute(ctx, []string{"TTL", "ttl_cnt"}); ttl.Type != resp.TypeInteger || ttl.Int < 58 {
		t.Fatalf("TTL after INCR = %+v, want >= 58", ttl)
	}

	// Overflow & underflow boundaries
	router.Execute(ctx, []string{"SET", "max", strconv.FormatInt(math.MaxInt64, 10)})
	router.Execute(ctx, []string{"SET", "min", strconv.FormatInt(math.MinInt64, 10)})
	for _, bad := range [][]string{
		{"INCR", "max"},
		{"INCRBY", "max", "1"},
		{"DECR", "min"},
		{"INCRBY", "min", "-1"},
		{"DECRBY", "min", "1"},
		{"DECRBY", "c", strconv.FormatInt(math.MinInt64, 10)},
	} {
		if got := router.Execute(ctx, bad); got.Type != resp.TypeError {
			t.Errorf("%v = %+v, want overflow error", bad, got)
		}
	}

	// Non-integer stored values
	for _, raw := range []string{"abc", "12.5", " 10", ""} {
		router.Execute(ctx, []string{"SET", "badint", raw})
		if got := router.Execute(ctx, []string{"INCR", "badint"}); got.Type != resp.TypeError {
			t.Errorf("INCR on %q = %+v, want error", raw, got)
		}
	}

	// INCRBYFLOAT: normal, negative, TTL preservation, NaN/Inf rejection
	router.Execute(ctx, []string{"SET", "f", "10.5", "EX", "60"})
	if got := router.Execute(ctx, []string{"INCRBYFLOAT", "f", "-0.5"}); !reflect.DeepEqual(got, resp.BulkString("10")) {
		t.Fatalf("INCRBYFLOAT -0.5 = %+v, want 10", got)
	}
	if ttl := router.Execute(ctx, []string{"TTL", "f"}); ttl.Type != resp.TypeInteger || ttl.Int < 58 {
		t.Fatalf("TTL after INCRBYFLOAT = %+v, want >= 58", ttl)
	}
	if got := router.Execute(ctx, []string{"INCRBYFLOAT", "f", "-10"}); !reflect.DeepEqual(got, resp.BulkString("0")) {
		t.Fatalf("INCRBYFLOAT -10 = %+v, want 0", got)
	}

	maxFloat := strconv.FormatFloat(math.MaxFloat64, 'e', -1, 64)
	router.Execute(ctx, []string{"SET", "bigf", maxFloat})
	for _, bad := range [][]string{
		{"INCRBYFLOAT", "f", "nan"},
		{"INCRBYFLOAT", "f", "inf"},
		{"INCRBYFLOAT", "f", "-inf"},
		{"INCRBYFLOAT", "f", "abc"},
		{"INCRBYFLOAT", "bigf", maxFloat}, // overflows to +Inf
	} {
		if got := router.Execute(ctx, bad); got.Type != resp.TypeError {
			t.Errorf("%v = %+v, want error", bad, got)
		}
	}
}

func TestStringMultiOps(t *testing.T) {
	router := command.NewDefaultRouter(store.New())
	ctx := context.Background()

	// Odd arg count errors without partial mutation
	if got := router.Execute(ctx, []string{"MSET", "a", "1", "b"}); got.Type != resp.TypeError {
		t.Fatalf("MSET odd = %+v, want error", got)
	}
	if got := router.Execute(ctx, []string{"GET", "a"}); !reflect.DeepEqual(got, resp.NullBulkString()) {
		t.Fatalf("GET a after failed MSET = %+v, want NullBulkString", got)
	}

	// MSET overwrites & clears TTL; duplicate key in same command uses last value
	router.Execute(ctx, []string{"SET", "a", "old", "EX", "60"})
	if got := router.Execute(ctx, []string{"MSET", "a", "1", "b", "2", "a", "3"}); !reflect.DeepEqual(got, resp.OK) {
		t.Fatalf("MSET = %+v, want OK", got)
	}
	if got := router.Execute(ctx, []string{"TTL", "a"}); !reflect.DeepEqual(got, resp.Integer(-1)) {
		t.Fatalf("TTL a after MSET = %+v, want -1", got)
	}
	if got := router.Execute(ctx, []string{"MGET", "a", "missing", "b", "a"}); !reflect.DeepEqual(got, resp.Array(
		resp.BulkString("3"), resp.NullBulkString(), resp.BulkString("2"), resp.BulkString("3"),
	)) {
		t.Fatalf("MGET = %+v", got)
	}

	// MSETNX odd args, conflict, and duplicate key in same command
	if got := router.Execute(ctx, []string{"MSETNX", "x", "1", "y"}); got.Type != resp.TypeError {
		t.Fatalf("MSETNX odd = %+v, want error", got)
	}
	if got := router.Execute(ctx, []string{"MSETNX", "b", "new", "c", "3"}); !reflect.DeepEqual(got, resp.Integer(0)) {
		t.Fatalf("MSETNX conflict = %+v, want 0", got)
	}
	if got := router.Execute(ctx, []string{"GET", "c"}); !reflect.DeepEqual(got, resp.NullBulkString()) {
		t.Fatalf("GET c after failed MSETNX = %+v, want NullBulkString", got)
	}
	if got := router.Execute(ctx, []string{"MSETNX", "c", "1", "c", "2"}); !reflect.DeepEqual(got, resp.Integer(1)) {
		t.Fatalf("MSETNX dup key = %+v, want 1", got)
	}
	if got := router.Execute(ctx, []string{"GET", "c"}); !reflect.DeepEqual(got, resp.BulkString("2")) {
		t.Fatalf("GET c = %+v, want 2", got)
	}
}

func TestStringRangesAndMutations(t *testing.T) {
	router := command.NewDefaultRouter(store.New())
	ctx := context.Background()

	// APPEND empty string creates empty key; preserves existing TTL
	if got := router.Execute(ctx, []string{"APPEND", "empty_a", ""}); !reflect.DeepEqual(got, resp.Integer(0)) {
		t.Fatalf("APPEND empty = %+v, want 0", got)
	}
	if got := router.Execute(ctx, []string{"GET", "empty_a"}); !reflect.DeepEqual(got, resp.BulkString("")) {
		t.Fatalf("GET empty_a = %+v, want empty BulkString", got)
	}

	router.Execute(ctx, []string{"SET", "msg", "hello", "EX", "60"})
	if got := router.Execute(ctx, []string{"APPEND", "msg", " world"}); !reflect.DeepEqual(got, resp.Integer(11)) {
		t.Fatalf("APPEND = %+v, want 11", got)
	}
	if ttl := router.Execute(ctx, []string{"TTL", "msg"}); ttl.Type != resp.TypeInteger || ttl.Int < 58 {
		t.Fatalf("TTL after APPEND = %+v, want >= 58", ttl)
	}

	// STRLEN counts raw bytes (UTF-8 + NUL)
	router.Execute(ctx, []string{"SET", "utf8", "a\x00🔥"})
	if got := router.Execute(ctx, []string{"STRLEN", "utf8"}); !reflect.DeepEqual(got, resp.Integer(6)) {
		t.Fatalf("STRLEN utf8 = %+v, want 6", got)
	}

	// GETRANGE & SUBSTR edge cases (negative clamping, empty, reversed, non-int)
	rangeCases := []struct {
		start, end, want string
	}{
		{"0", "4", "hello"},
		{"-5", "-1", "world"},
		{"-100", "4", "hello"},
		{"-100", "-1", "hello world"},
		{"-100", "-50", ""},
		{"6", "100", "world"},
		{"50", "100", ""},
		{"8", "2", ""},
	}
	for _, tc := range rangeCases {
		if got := router.Execute(ctx, []string{"GETRANGE", "msg", tc.start, tc.end}); !reflect.DeepEqual(got, resp.BulkString(tc.want)) {
			t.Errorf("GETRANGE(%s, %s) = %+v, want %q", tc.start, tc.end, got, tc.want)
		}
		if got := router.Execute(ctx, []string{"SUBSTR", "msg", tc.start, tc.end}); !reflect.DeepEqual(got, resp.BulkString(tc.want)) {
			t.Errorf("SUBSTR(%s, %s) = %+v, want %q", tc.start, tc.end, got, tc.want)
		}
	}
	if got := router.Execute(ctx, []string{"GETRANGE", "msg", "abc", "2"}); got.Type != resp.TypeError {
		t.Fatalf("GETRANGE bad start = %+v, want error", got)
	}

	// SETRANGE: empty patch on missing key must NOT create key; preserves TTL; negative offset errors
	if got := router.Execute(ctx, []string{"SETRANGE", "no_create", "5", ""}); !reflect.DeepEqual(got, resp.Integer(0)) {
		t.Fatalf("SETRANGE empty missing = %+v, want 0", got)
	}
	if got := router.Execute(ctx, []string{"GET", "no_create"}); !reflect.DeepEqual(got, resp.NullBulkString()) {
		t.Fatalf("GET no_create = %+v, want NullBulkString", got)
	}
	if got := router.Execute(ctx, []string{"SETRANGE", "msg", "6", "Redis"}); !reflect.DeepEqual(got, resp.Integer(11)) {
		t.Fatalf("SETRANGE = %+v, want 11", got)
	}
	if ttl := router.Execute(ctx, []string{"TTL", "msg"}); ttl.Type != resp.TypeInteger || ttl.Int < 58 {
		t.Fatalf("TTL after SETRANGE = %+v, want >= 58", ttl)
	}
	if got := router.Execute(ctx, []string{"SETRANGE", "pad", "3", "hi"}); !reflect.DeepEqual(got, resp.Integer(5)) {
		t.Fatalf("SETRANGE pad = %+v, want 5", got)
	}
	if got := router.Execute(ctx, []string{"GET", "pad"}); !reflect.DeepEqual(got, resp.BulkString("\x00\x00\x00hi")) {
		t.Fatalf("GET pad = %+v", got)
	}
	if got := router.Execute(ctx, []string{"SETRANGE", "pad", "-1", "x"}); got.Type != resp.TypeError {
		t.Fatalf("SETRANGE negative offset = %+v, want error", got)
	}

	// GETSET clears previous TTL
	router.Execute(ctx, []string{"SET", "gs", "first", "EX", "60"})
	if got := router.Execute(ctx, []string{"GETSET", "gs", "second"}); !reflect.DeepEqual(got, resp.BulkString("first")) {
		t.Fatalf("GETSET = %+v, want first", got)
	}
	if got := router.Execute(ctx, []string{"TTL", "gs"}); !reflect.DeepEqual(got, resp.Integer(-1)) {
		t.Fatalf("TTL after GETSET = %+v, want -1", got)
	}

	// GETEX: PX, EXAT past (returns value then deletes!), invalid option on missing key still errors
	if got := router.Execute(ctx, []string{"GETEX", "missing", "BADOPT"}); got.Type != resp.TypeError {
		t.Fatalf("GETEX missing BADOPT = %+v, want error", got)
	}
	if got := router.Execute(ctx, []string{"GETEX", "gs", "PX", "60000"}); !reflect.DeepEqual(got, resp.BulkString("second")) {
		t.Fatalf("GETEX PX = %+v, want second", got)
	}
	if got := router.Execute(ctx, []string{"GETEX", "gs", "EXAT", "1"}); !reflect.DeepEqual(got, resp.BulkString("second")) {
		t.Fatalf("GETEX EXAT past = %+v, want second", got)
	}
	if got := router.Execute(ctx, []string{"GET", "gs"}); !reflect.DeepEqual(got, resp.NullBulkString()) {
		t.Fatalf("GET gs after past EXAT = %+v, want NullBulkString", got)
	}

	// GETDEL
	router.Execute(ctx, []string{"SET", "gd", "bye"})
	if got := router.Execute(ctx, []string{"GETDEL", "gd"}); !reflect.DeepEqual(got, resp.BulkString("bye")) {
		t.Fatalf("GETDEL = %+v, want bye", got)
	}
	if got := router.Execute(ctx, []string{"GETDEL", "gd"}); !reflect.DeepEqual(got, resp.NullBulkString()) {
		t.Fatalf("GETDEL twice = %+v, want NullBulkString", got)
	}
}

func TestStringLCS(t *testing.T) {
	router := command.NewDefaultRouter(store.New())
	ctx := context.Background()

	// Missing / disjoint / identical
	if got := router.Execute(ctx, []string{"LCS", "m1", "m2"}); !reflect.DeepEqual(got, resp.BulkString("")) {
		t.Fatalf("LCS missing = %+v, want empty", got)
	}
	router.Execute(ctx, []string{"MSET", "a", "abc", "b", "xyz", "c", "abc"})
	if got := router.Execute(ctx, []string{"LCS", "a", "b", "LEN"}); !reflect.DeepEqual(got, resp.Integer(0)) {
		t.Fatalf("LCS disjoint LEN = %+v, want 0", got)
	}
	if got := router.Execute(ctx, []string{"LCS", "a", "c"}); !reflect.DeepEqual(got, resp.BulkString("abc")) {
		t.Fatalf("LCS identical = %+v, want abc", got)
	}

	// Standard Redis docs example: ohmytext vs mynewtext
	router.Execute(ctx, []string{"MSET", "k1", "ohmytext", "k2", "mynewtext"})
	if got := router.Execute(ctx, []string{"LCS", "k1", "k2"}); !reflect.DeepEqual(got, resp.BulkString("mytext")) {
		t.Fatalf("LCS = %+v, want mytext", got)
	}
	if got := router.Execute(ctx, []string{"LCS", "k1", "k2", "LEN"}); !reflect.DeepEqual(got, resp.Integer(6)) {
		t.Fatalf("LCS LEN = %+v, want 6", got)
	}

	// IDX without WITHMATCHLEN (returns both contiguous matches: [4..7]/[5..8] and [2..3]/[0..1])
	idxAll := router.Execute(ctx, []string{"LCS", "k1", "k2", "IDX"})
	wantAll := resp.Array(
		resp.BulkString("matches"),
		resp.Array(
			resp.Array(
				resp.Array(resp.Integer(4), resp.Integer(7)),
				resp.Array(resp.Integer(5), resp.Integer(8)),
			),
			resp.Array(
				resp.Array(resp.Integer(2), resp.Integer(3)),
				resp.Array(resp.Integer(0), resp.Integer(1)),
			),
		),
		resp.BulkString("len"),
		resp.Integer(6),
	)
	if !reflect.DeepEqual(idxAll, wantAll) {
		t.Fatalf("LCS IDX =\n got: %+v\nwant: %+v", idxAll, wantAll)
	}

	// IDX with MINMATCHLEN + WITHMATCHLEN
	idxFiltered := router.Execute(ctx, []string{"LCS", "k1", "k2", "IDX", "WITHMATCHLEN", "MINMATCHLEN", "4"})
	wantFiltered := resp.Array(
		resp.BulkString("matches"),
		resp.Array(
			resp.Array(
				resp.Array(resp.Integer(4), resp.Integer(7)),
				resp.Array(resp.Integer(5), resp.Integer(8)),
				resp.Integer(4),
			),
		),
		resp.BulkString("len"),
		resp.Integer(6),
	)
	if !reflect.DeepEqual(idxFiltered, wantFiltered) {
		t.Fatalf("LCS IDX filtered =\n got: %+v\nwant: %+v", idxFiltered, wantFiltered)
	}

	// Invalid LCS flags
	for _, bad := range [][]string{
		{"LCS", "k1", "k2", "BAD"},
		{"LCS", "k1", "k2", "MINMATCHLEN"},
		{"LCS", "k1", "k2", "MINMATCHLEN", "-1"},
		{"LCS", "k1", "k2", "MINMATCHLEN", "abc"},
	} {
		if got := router.Execute(ctx, bad); got.Type != resp.TypeError {
			t.Errorf("%v = %+v, want error", bad, got)
		}
	}
}
