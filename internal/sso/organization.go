package sso

import "github.com/gin-gonic/gin"

type DepartmentMembership struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	IsManager bool   `json:"is_manager"`
}

type Organization struct {
	Version     string `json:"version"`
	Departments []struct {
		ID        string  `json:"id"`
		ParentID  *string `json:"parent_id"`
		Name      string  `json:"name"`
		SortOrder int     `json:"sort_order"`
		Status    string  `json:"status"`
	} `json:"departments"`
}

// AddOrganization adds optional organization metadata to a verified session profile.
func (s *Service) AddOrganization(c *gin.Context, profile gin.H) {
	externalID := c.GetString("externalUserID")
	if externalID == "" {
		return
	}
	cached, _ := c.Get("heliosIdentity")
	info, _ := cached.(*Identity)
	if info == nil {
		var err error
		info, err = s.remote(c.Request.Context(), "/api/sso/identity", gin.H{"user_id": externalID})
		if err != nil {
			return
		}
	}
	if info.User.ID != externalID {
		return
	}
	if info.User.Departments != nil {
		profile["departments"] = info.User.Departments
	}
	if info.Organization != nil {
		profile["organization"] = info.Organization
	}
}
