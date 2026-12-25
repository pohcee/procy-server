package sharedstorage

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/cloudstorage"
)

// Grant is a folder of shared storage (relative to its root, "" or ending with "/") a person may read, or read and
// write. It is the shape of a Credential Access Boundary rule (share/storage/gcs.Rule).
type Grant struct {
	Prefix string `json:"folder"`
	Write  bool   `json:"write"`
}

// MaxGrants is the most grants one person may have: a downscoped token has at most 10 rules.
const MaxGrants = 10

// MaxRules is the most rules an organization may have.
const MaxRules = 200

// MaxGroupLength bounds the group name of a rule.
const MaxGroupLength = 150

// Effective returns what the rules give a member of groups, merged: each folder once with the widest access, and
// without the folders inside another that gives the same or wider access; sorted by folder. Administrators read and
// write everything.
func Effective(rules []Rule, groups []string, admin bool) []Grant {
	if admin {
		return []Grant{{Prefix: "", Write: true}}
	}
	byFolder := map[string]bool{}
	for _, r := range rules {
		if !slices.Contains(groups, r.Group) {
			continue
		}
		byFolder[r.Folder] = byFolder[r.Folder] || r.Access == Write
	}
	out := []Grant{}
	for folder, write := range byFolder {
		covered := false
		for other, otherWrite := range byFolder {
			if other != folder && strings.HasPrefix(folder, other) && (otherWrite || !write) {
				covered = true
				break
			}
		}
		if !covered {
			out = append(out, Grant{Prefix: folder, Write: write})
		}
	}
	slices.SortFunc(out, func(a, b Grant) int { return strings.Compare(a.Prefix, b.Prefix) })
	return out
}

// ReadOnly returns grants with write taken away, merged again (a write folder inside a read folder goes).
func ReadOnly(grants []Grant) []Grant {
	rules := make([]Rule, 0, len(grants))
	for _, g := range grants {
		rules = append(rules, Rule{Group: "-", Folder: g.Prefix, Access: Read})
	}
	return Effective(rules, []string{"-"}, false)
}

// AccessOf says what grants give: "write" when any folder may be written, "read", or "none".
func AccessOf(grants []Grant) string {
	if len(grants) == 0 {
		return "none"
	}
	for _, g := range grants {
		if g.Write {
			return string(Write)
		}
	}
	return string(Read)
}

// NormalizeFolder returns a folder of shared storage as stored ("" or "a/b/"); see cloudstorage.NormalizePrefix.
func NormalizeFolder(f string) (string, error) {
	return cloudstorage.NormalizePrefix(f)
}

// ErrCodeInvalid is the error code of shared storage settings or rules that aren't valid (400).
const ErrCodeInvalid = "invalid_shared_storage"

func invalid(format string, args ...any) error {
	return errors2.APIError{Message: fmt.Sprintf(format, args...), HTTPStatus: http.StatusBadRequest, ErrCode: ErrCodeInvalid}
}

// NormalizeRules checks rules and returns them normalized: a group, a valid folder, access read or write, each group
// and folder once, at most MaxRules.
func NormalizeRules(rules []Rule) ([]Rule, error) {
	if len(rules) > MaxRules {
		return nil, invalid("at most %d rules", MaxRules)
	}
	out := make([]Rule, 0, len(rules))
	seen := map[[2]string]bool{}
	for i, r := range rules {
		r.Group = strings.TrimSpace(r.Group)
		if r.Group == "" || len(r.Group) > MaxGroupLength {
			return nil, invalid("rule %d: a user group is required (at most %d characters)", i+1, MaxGroupLength)
		}
		folder, err := NormalizeFolder(r.Folder)
		if err != nil {
			return nil, invalid("rule %d: folder %v", i+1, err)
		}
		r.Folder = folder
		if r.Access != Read && r.Access != Write {
			return nil, invalid(`rule %d: access must be "read" or "write"`, i+1)
		}
		k := [2]string{r.Group, r.Folder}
		if seen[k] {
			return nil, invalid("rule %d: the group %q has another rule for the folder %q", i+1, r.Group, r.Folder)
		}
		seen[k] = true
		out = append(out, r)
	}
	return out, nil
}

// UserGroups is a user and their groups, to check rules.
type UserGroups struct {
	Username string
	Groups   []string
	Admin    bool
}

// TooManyRulesError: the rules would give User more than MaxGrants folders (422 too_many_rules).
type TooManyRulesError struct {
	User  string
	Count int
}

func (e *TooManyRulesError) Error() string {
	return fmt.Sprintf("these rules give %s access to %d folders; at most %d per person (a token can carry no more)",
		e.User, e.Count, MaxGrants)
}

// CheckRules returns a *TooManyRulesError when the rules give any of users (administrators aside) more than
// MaxGrants folders, the first in the order of users.
func CheckRules(rules []Rule, users []UserGroups) error {
	for _, u := range users {
		if u.Admin {
			continue
		}
		if n := len(Effective(rules, u.Groups, false)); n > MaxGrants {
			return &TooManyRulesError{User: u.Username, Count: n}
		}
	}
	return nil
}
