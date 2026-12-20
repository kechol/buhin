// SPDX-License-Identifier: GPL-3.0-only

package rules

import (
	"errors"
	"os"
	"strconv"

	"go.yaml.in/yaml/v3"
)

// Category is one entry of rules/categories.yaml.
type Category struct {
	Name       string `json:"name"`
	Wappalyzer int    `json:"wappalyzer,omitempty"`
}

// Categories maps a category slug to its definition.
type Categories map[string]Category

// CategoriesSchema identifies the format of rules/categories.yaml.
const CategoriesSchema = "buhin.categories/v1"

// LoadCategories reads rules/categories.yaml:
//
//	schema: buhin.categories/v1
//	categories:
//	  cms: {name: CMS, wappalyzer: 1}
func LoadCategories(path string) (Categories, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseCategories(path, data)
}

// ParseCategories parses the content of rules/categories.yaml.
func ParseCategories(file string, data []byte) (Categories, error) {
	root, err := parseStrictYAML(file, data)
	if err != nil {
		return nil, err
	}
	if root.Kind != yaml.MappingNode {
		return nil, errAt(file, root, "expected a mapping")
	}
	cats := Categories{}
	var sawSchema bool
	for i := 0; i < len(root.Content); i += 2 {
		k, v := root.Content[i], root.Content[i+1]
		switch k.Value {
		case "schema":
			if v.Value != CategoriesSchema {
				return nil, errAt(file, v, "schema must be %s", CategoriesSchema)
			}
			sawSchema = true
		case "categories":
			if v.Kind != yaml.MappingNode {
				return nil, errAt(file, v, "categories must be a mapping")
			}
			for j := 0; j < len(v.Content); j += 2 {
				slug, def := v.Content[j], v.Content[j+1]
				if !slugPattern(slug.Value) {
					return nil, errAt(file, slug, "invalid category slug %q", slug.Value)
				}
				c, err := parseCategory(file, def)
				if err != nil {
					return nil, err
				}
				cats[slug.Value] = c
			}
		default:
			return nil, errAt(file, k, "unknown key %q", k.Value)
		}
	}
	if !sawSchema {
		return nil, &Error{File: file, Msg: "missing schema"}
	}
	return cats, nil
}

func parseCategory(file string, n *yaml.Node) (Category, error) {
	var c Category
	if n.Kind != yaml.MappingNode {
		return c, errAt(file, n, "category must be a mapping")
	}
	for i := 0; i < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		switch k.Value {
		case "name":
			c.Name = v.Value
		case "wappalyzer":
			id, err := strconv.Atoi(v.Value)
			if err != nil {
				return c, errAt(file, v, "wappalyzer must be an integer")
			}
			c.Wappalyzer = id
		default:
			return c, errAt(file, k, "unknown key %q", k.Value)
		}
	}
	if c.Name == "" {
		return c, errAt(file, n, "category needs a name")
	}
	return c, nil
}

func slugPattern(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

// check reports categories of r that are not defined.
func (c Categories) check(file string, r *Rule, at func([]string) *yaml.Node) error {
	var errs []error
	each := func(list []string, path ...string) {
		for i, slug := range list {
			if _, ok := c[slug]; !ok {
				errs = append(errs, errAt(file, at(append(path, strconv.Itoa(i))), "unknown category %q", slug))
			}
		}
	}
	each(r.Categories, "categories")
	if r.Relations != nil {
		each(r.Relations.RequiresCategory, "relations", "requires_category")
	}
	if r.Patch != nil && r.Patch.Set != nil {
		each(r.Patch.Set.Categories, "patch", "set", "categories")
		if r.Patch.Set.Relations != nil {
			each(r.Patch.Set.Relations.RequiresCategory, "patch", "set", "relations", "requires_category")
		}
	}
	return errors.Join(errs...)
}
