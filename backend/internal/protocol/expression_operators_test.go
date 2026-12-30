package protocol

import (
	"reflect"
	"strings"
	"testing"
)

func TestEvaluateManifestOperatorUnknown(t *testing.T) {
	_, err := evaluateManifestValue(map[string]any{"$bogus": true}, map[string]any{})
	if err == nil || !strings.Contains(err.Error(), `unsupported manifest operator "$bogus"`) {
		t.Fatalf("error = %v", err)
	}
}

func TestEvaluateManifestOperatorTypeErrors(t *testing.T) {
	cases := []struct {
		name     string
		template map[string]any
		want     string
	}{
		{name: "ref path", template: map[string]any{"$ref": 1}, want: "$ref requires a string path"},
		{name: "coalesce array", template: map[string]any{"$coalesce": "x"}, want: "$coalesce requires an array"},
		{name: "concat array", template: map[string]any{"$concat": 1}, want: "$concat requires an array"},
		{name: "map object", template: map[string]any{"$map": []any{}}, want: "$map requires an object"},
		{name: "at shape", template: map[string]any{"$at": []any{1}}, want: "$at requires [array, index]"},
		{name: "sum array", template: map[string]any{"$sum": "x"}, want: "$sum requires an array"},
		{name: "split shape", template: map[string]any{"$split": []any{"x"}}, want: "$split requires [value, separator]"},
		{name: "split separator", template: map[string]any{"$split": []any{"x", ""}}, want: "$split separator must not be empty"},
		{name: "if object", template: map[string]any{"$if": []any{}}, want: "$if requires an object"},
		{name: "switch object", template: map[string]any{"$switch": []any{}}, want: "$switch requires an object"},
		{name: "add empty", template: map[string]any{"$add": []any{}}, want: "$add requires an array"},
		{name: "divide arity", template: map[string]any{"$divide": []any{1}}, want: "$divide requires [numerator, denominator]"},
		{name: "ceil step positive", template: map[string]any{"$ceilStep": []any{1, 0}}, want: "$ceilStep step must be positive"},
		{name: "eq arity", template: map[string]any{"$eq": []any{1}}, want: "$eq requires two operands"},
		{name: "eq operand", template: map[string]any{"$eq": 1}, want: "$eq requires an array"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := evaluateManifestValue(tc.template, map[string]any{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestEvaluateManifestOperatorBoundaries(t *testing.T) {
	cases := []struct {
		name     string
		template any
		want     any
	}{
		{name: "coalesce skips empty", template: map[string]any{"$coalesce": []any{" ", nil, "fallback"}}, want: "fallback"},
		{name: "coalesce all empty", template: map[string]any{"$coalesce": []any{"", nil, []any{}}}, want: nil},
		{name: "first empty", template: map[string]any{"$first": []any{}}, want: nil},
		{name: "last", template: map[string]any{"$last": []any{1, 2, 3}}, want: 3},
		{name: "at negative", template: map[string]any{"$at": []any{[]any{1, 2}, -1}}, want: nil},
		{name: "at past end", template: map[string]any{"$at": []any{[]any{1, 2}, 2}}, want: nil},
		{name: "at index", template: map[string]any{"$at": []any{[]any{1, 2}, 1}}, want: 2},
		{name: "len runes", template: map[string]any{"$len": "中文ab"}, want: 4},
		{name: "len scalar", template: map[string]any{"$len": 42}, want: 0},
		{name: "ceil step", template: map[string]any{"$ceilStep": []any{11, 5}}, want: 15},
		{name: "add", template: map[string]any{"$add": []any{1, 2, 3.5}}, want: 6.5},
		{name: "multiply", template: map[string]any{"$multiply": []any{2, 3}}, want: 6},
		{name: "min", template: map[string]any{"$min": []any{3, 1, 2}}, want: 1},
		{name: "max", template: map[string]any{"$max": []any{3, 1, 2}}, want: 3},
		{name: "omit empty", template: map[string]any{"$omitEmpty": "  "}, want: nil},
		{name: "omit value", template: map[string]any{"$omitEmpty": "x"}, want: "x"},
		{name: "lower", template: map[string]any{"$lower": " AbC "}, want: " abc "},
		{name: "upper", template: map[string]any{"$upper": "abc"}, want: "ABC"},
		{name: "trim", template: map[string]any{"$trim": "  x "}, want: "x"},
		{name: "to int", template: map[string]any{"$toInt": "7.9"}, want: 7},
		{name: "to float invalid", template: map[string]any{"$toFloat": "nope"}, want: nil},
		{name: "to bool", template: map[string]any{"$toBool": "false"}, want: false},
		{name: "not", template: map[string]any{"$not": "false"}, want: true},
		{name: "and", template: map[string]any{"$and": []any{true, 1, "yes"}}, want: true},
		{name: "and false", template: map[string]any{"$and": []any{true, 0}}, want: false},
		{name: "or", template: map[string]any{"$or": []any{false, 0, "no"}}, want: false},
		{name: "or true", template: map[string]any{"$or": []any{false, 0, "yes"}}, want: true},
		{name: "in", template: map[string]any{"$in": []any{"a", []any{"b", "a"}}}, want: true},
		{name: "in miss", template: map[string]any{"$in": []any{"c", []any{"b", "a"}}}, want: false},
		{name: "eq object", template: map[string]any{"$eq": []any{map[string]any{"a": 1}, map[string]any{"a": 1}}}, want: true},
		{name: "ne", template: map[string]any{"$ne": []any{1, 2}}, want: true},
		{name: "gt", template: map[string]any{"$gt": []any{2, 1}}, want: true},
		{name: "lte", template: map[string]any{"$lte": []any{2, 1}}, want: false},
		{name: "concat", template: map[string]any{"$concat": []any{"a", nil, 1, true}}, want: "a1true"},
		{name: "merge", template: map[string]any{"$merge": []any{map[string]any{"a": 1}, map[string]any{"b": 2}}}, want: map[string]any{"a": 1, "b": 2}},
		{name: "conditional", template: map[string]any{"$if": map[string]any{"condition": true, "then": "yes", "else": "no"}}, want: "yes"},
		{name: "switch default", template: map[string]any{"$switch": map[string]any{
			"cases":   []any{map[string]any{"when": false, "then": "a"}},
			"default": "fallback",
		}}, want: "fallback"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := evaluateManifestValue(tc.template, map[string]any{})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("value = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestEvaluateManifestNestedExpressions(t *testing.T) {
	env := map[string]any{"items": []any{
		map[string]any{"id": "a", "tags": []any{"x", "y"}},
		map[string]any{"id": "b", "tags": []any{"z", "x"}},
		map[string]any{"id": "c", "tags": []any{"y"}},
	}}
	filtered, err := evaluateManifestValue(map[string]any{
		"$filter": map[string]any{
			"from": map[string]any{"$ref": "items"},
			"as":   "row",
			"where": map[string]any{"$gt": []any{
				map[string]any{"$len": map[string]any{"$ref": "row.tags"}},
				1,
			}},
		},
	}, env)
	if err != nil {
		t.Fatal(err)
	}
	rows, ok := filtered.([]any)
	if !ok || len(rows) != 2 {
		t.Fatalf("filtered = %#v", filtered)
	}
	flat, err := evaluateManifestValue(map[string]any{
		"$flatMap": map[string]any{
			"from": map[string]any{"$ref": "items"},
			"as":   "row",
			"in":   map[string]any{"$ref": "row.tags"},
		},
	}, env)
	if err != nil {
		t.Fatal(err)
	}
	if tags, ok := flat.([]any); !ok || len(tags) != 5 {
		t.Fatalf("flat = %#v", flat)
	}
	indexed, err := evaluateManifestValue(map[string]any{
		"$indexObject": map[string]any{
			"from": map[string]any{
				"$map": map[string]any{
					"from": map[string]any{"$ref": "items"},
					"as":   "row",
					"in": map[string]any{
						"$concat": []any{map[string]any{"$ref": "row.id"}, "-", map[string]any{"$ref": "rowIndex"}},
					},
				},
			},
			"prefix": "k",
			"max":    2,
			"value":  map[string]any{"$ref": "item"},
		},
	}, env)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"k0": "a-0", "k1": "b-1"}
	if !reflect.DeepEqual(indexed, want) {
		t.Fatalf("indexed = %#v, want %#v", indexed, want)
	}
}

func TestEvaluateManifestJSONAndSortByOrder(t *testing.T) {
	sorted, err := evaluateManifestValue(map[string]any{
		"$sortByOrder": []any{
			map[string]any{"order": 2, "value": "b"},
			map[string]any{"order": 1, "value": "a"},
		},
	}, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	items, ok := sorted.([]any)
	if !ok || len(items) != 2 || items[0].(map[string]any)["value"] != "a" {
		t.Fatalf("sorted = %#v", sorted)
	}
	encoded, err := evaluateManifestValue(map[string]any{"$json": map[string]any{"a": 1}}, map[string]any{})
	if err != nil || encoded != `{"a":1}` {
		t.Fatalf("json = %#v, err = %v", encoded, err)
	}
	matched, err := evaluateManifestValue(map[string]any{"$countMatches": []any{"a1b2c3", `\d`}}, map[string]any{})
	if err != nil || matched != 3 {
		t.Fatalf("countMatches = %#v, err = %v", matched, err)
	}
}
