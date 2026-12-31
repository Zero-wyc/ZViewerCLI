package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSelectUgcTarget(t *testing.T) {
	info := &BilibiliVideoInfo{
		Cid: 101,
		Pages: []BilibiliVideoPage{
			{Cid: 101, Page: 1, Part: "前言", Duration: 120},
			{Cid: 202, Page: 2, Part: "正片", Duration: 3600},
			{Cid: 303, Page: 3, Part: "花絮", Duration: 300},
		},
	}

	cases := []struct {
		name     string
		cid      int64
		page     int
		wantCid  int64
		wantPage int
	}{
		{name: "cid 命中第二 P", cid: 202, page: 0, wantCid: 202, wantPage: 2},
		{name: "仅传 page 定位第二 P", cid: 0, page: 2, wantCid: 202, wantPage: 2},
		{name: "旧 cid 不在分 P 中时按 page 回退", cid: 999, page: 3, wantCid: 303, wantPage: 3},
		{name: "cid 与 page 冲突时以 cid 命中为准", cid: 303, page: 2, wantCid: 303, wantPage: 3},
		{name: "page 超出范围落最后一 P", cid: 0, page: 99, wantCid: 303, wantPage: 3},
		{name: "cid 与 page 均未传时默认首 P", cid: 0, page: 0, wantCid: 101, wantPage: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotCid, gotPage := selectUgcTarget(info, tc.cid, tc.page)
			if gotCid != tc.wantCid || gotPage != tc.wantPage {
				t.Fatalf("selectUgcTarget(cid=%d,page=%d) = (%d,%d)，期望 (%d,%d)",
					tc.cid, tc.page, gotCid, gotPage, tc.wantCid, tc.wantPage)
			}
		})
	}
}

func TestSelectUgcTargetSinglePage(t *testing.T) {
	info := &BilibiliVideoInfo{Cid: 888}
	gotCid, gotPage := selectUgcTarget(info, 0, 0)
	if gotCid != 888 || gotPage != 1 {
		t.Fatalf("单 P 默认目标 = (%d,%d)，期望 (888,1)", gotCid, gotPage)
	}
	gotCid, _ = selectUgcTarget(info, 999, 0)
	if gotCid != 999 {
		t.Fatalf("单 P 显式 cid 应原样沿用，实际 %d", gotCid)
	}
}

func TestHandleResolveAcceptsPageParam(t *testing.T) {
	agent := newAgent(0, &LocalConfig{ResolveSource: resolveSourceLocal})
	handler := http.HandlerFunc(agent.handleResolve)

	cases := []struct {
		name     string
		query    string
		wantCode int
		wantBody string
	}{
		{
			name:     "仅传 page 不再报缺 cid",
			query:    "?bvid=BV1xx411c7mD&page=2",
			wantCode: http.StatusBadRequest,
			wantBody: "缺少 B站 Cookie",
		},
		{
			name:     "page 非正整数报格式错误",
			query:    "?bvid=BV1xx411c7mD&page=abc",
			wantCode: http.StatusBadRequest,
			wantBody: "page 格式错误",
		},
		{
			name:     "cid 与 page 都缺失仍报缺参数",
			query:    "?bvid=BV1xx411c7mD",
			wantCode: http.StatusBadRequest,
			wantBody: "缺少 bvid 或 cid",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/resolve"+tc.query, nil)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.wantCode {
				t.Fatalf("状态码 = %d，期望 %d（body=%s）", rec.Code, tc.wantCode, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), tc.wantBody) {
				t.Fatalf("响应 = %s，期望包含 %q", rec.Body.String(), tc.wantBody)
			}
		})
	}
}
