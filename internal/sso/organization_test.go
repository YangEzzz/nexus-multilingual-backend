package sso

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"choice-matrix-backend/internal/config"
	"github.com/gin-gonic/gin"
)

func TestProfileOrganization(t *testing.T) {
	for _, tc := range []struct {
		name, id, fields string
		want             bool
	}{
		{"department data", "member", `,"departments":[{"id":"d","name":"研发部","status":"active","is_manager":true}]`, true},
		{"legacy response", "member", "", false},
		{"different user", "other", `,"departments":[]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/sso/identity" {
					t.Errorf("unexpected identity path %s", r.URL.Path)
				}
				org := ""
				if tc.fields != "" {
					org = `,"organization":{"version":"v","departments":[{"id":"d","parent_id":null,"name":"研发部","sort_order":0,"status":"active"}]}`
				}
				_, _ = io.WriteString(w, `{"code":200,"data":{"user":{"id":"`+tc.id+`"`+tc.fields+`},"project_id_string":"project","role_in_project":"member"`+org+`}}`)
			}))
			defer server.Close()

			service := New(nil, config.Config{HeliosInternalURL: server.URL, HeliosProjectID: "project", HeliosAllowedRoles: []string{"member"}})
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodGet, "/auth/me", nil)
			ctx.Set("externalUserID", "member")
			profile := gin.H{"role": "member"}
			service.AddOrganization(ctx, profile)
			if !tc.want {
				if len(profile) != 1 {
					t.Fatalf("unexpected department data: %#v", profile)
				}
				return
			}
			memberships, ok := profile["departments"].([]DepartmentMembership)
			if !ok || len(memberships) != 1 || !memberships[0].IsManager || !strings.Contains(memberships[0].Name, "研发") {
				t.Fatalf("invalid memberships: %#v", profile["departments"])
			}
			organization, ok := profile["organization"].(*Organization)
			if !ok || organization.Version != "v" || len(organization.Departments) != 1 || organization.Departments[0].ParentID != nil {
				t.Fatalf("invalid organization: %#v", profile["organization"])
			}
		})
	}
}
