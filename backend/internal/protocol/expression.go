package protocol

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"yingce/backend/internal/outbound"
)

// Manifest expressions are JSON values with a deliberately small set of
// $-prefixed operators. They can construct provider payloads without running
// plugin code or exposing host objects.
func evaluateManifestValue(template any, env map[string]any) (any, error) {
	switch value := template.(type) {
	case nil, bool, float64, float32, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return value, nil
	case string:
		trimmed := strings.TrimSpace(value)
		if strings.HasPrefix(trimmed, "${") && strings.HasSuffix(trimmed, "}") {
			return manifestPathValue(env, strings.TrimSpace(trimmed[2:len(trimmed)-1])), nil
		}
		return value, nil
	case []any:
		result := make([]any, 0, len(value))
		for _, item := range value {
			evaluated, err := evaluateManifestValue(item, env)
			if err != nil {
				return nil, err
			}
			if evaluated != nil {
				result = append(result, evaluated)
			}
		}
		return result, nil
	case map[string]any:
		if len(value) == 1 {
			for operator, operand := range value {
				if strings.HasPrefix(operator, "$") {
					return evaluateManifestOperator(operator, operand, env)
				}
			}
		}
		result := make(map[string]any, len(value))
		for key, item := range value {
			evaluated, err := evaluateManifestValue(item, env)
			if err != nil {
				return nil, fmt.Errorf("evaluate %s: %w", key, err)
			}
			if evaluated != nil {
				result[key] = evaluated
			}
		}
		return result, nil
	default:
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil, fmt.Errorf("unsupported manifest template value %T", template)
		}
		var normalized any
		if err := json.Unmarshal(encoded, &normalized); err != nil {
			return nil, err
		}
		return evaluateManifestValue(normalized, env)
	}
}

type manifestOperatorHandler func(operator string, operand any, env map[string]any) (any, error)

var manifestOperatorHandlers map[string]manifestOperatorHandler

func init() {
	manifestOperatorHandlers = map[string]manifestOperatorHandler{
		"$ref":            manifestOpRef,
		"$literal":        manifestOpLiteral,
		"$coalesce":       manifestOpCoalesce,
		"$default":        manifestOpCoalesce,
		"$concat":         manifestOpConcat,
		"$concatArrays":   manifestOpConcatArrays,
		"$map":            manifestOpMap,
		"$flatMap":        manifestOpFlatMap,
		"$filter":         manifestOpFilter,
		"$indexObject":    manifestOpIndexObject,
		"$first":          manifestOpFirst,
		"$last":           manifestOpLast,
		"$at":             manifestOpAt,
		"$len":            manifestOpLen,
		"$publicHttpsUrl": manifestOpPublicHTTPSURL,
		"$publicMediaUrl": manifestOpPublicMediaURL,
		"$sum":            manifestOpSum,
		"$countMatches":   manifestOpCountMatches,
		"$split":          manifestOpSplit,
		"$if":             manifestOpIf,
		"$switch":         manifestOpSwitch,
		"$omitEmpty":      manifestOpOmitEmpty,
		"$lower":          manifestOpLower,
		"$upper":          manifestOpUpper,
		"$trim":           manifestOpTrim,
		"$toString":       manifestOpToString,
		"$toInt":          manifestOpToInt,
		"$toFloat":        manifestOpToFloat,
		"$toBool":         manifestOpToBool,
		"$dataMime":       manifestOpDataMIME,
		"$dataPayload":    manifestOpDataPayload,
		"$json":           manifestOpJSON,
		"$merge":          manifestOpMerge,
		"$sortByOrder":    manifestOpSortByOrder,
		"$add":            manifestOpAdd,
		"$multiply":       manifestOpMultiply,
		"$divide":         manifestOpDivide,
		"$min":            manifestOpMin,
		"$max":            manifestOpMax,
		"$ceilStep":       manifestOpCeilStep,
		"$eq":             manifestOpEQ,
		"$ne":             manifestOpNE,
		"$gt":             manifestOpGT,
		"$gte":            manifestOpGTE,
		"$lt":             manifestOpLT,
		"$lte":            manifestOpLTE,
		"$in":             manifestOpIn,
		"$and":            manifestOpAnd,
		"$or":             manifestOpOr,
		"$not":            manifestOpNot,
	}
}

func evaluateManifestOperator(operator string, operand any, env map[string]any) (any, error) {
	handler, ok := manifestOperatorHandlers[operator]
	if !ok {
		return nil, fmt.Errorf("unsupported manifest operator %q", operator)
	}
	return handler(operator, operand, env)
}

func manifestEvaluateOperands(values []any, env map[string]any) ([]any, error) {
	evaluated := make([]any, 0, len(values))
	for _, item := range values {
		value, err := evaluateManifestValue(item, env)
		if err != nil {
			return nil, err
		}
		evaluated = append(evaluated, value)
	}
	return evaluated, nil
}

func manifestEvaluateArrayOperand(operator string, operand any, env map[string]any) ([]any, error) {
	values, ok := operand.([]any)
	if !ok {
		return nil, fmt.Errorf("%s requires an array", operator)
	}
	return manifestEvaluateOperands(values, env)
}

func manifestEvaluateTextOperand(operand any, env map[string]any) (string, error) {
	value, err := evaluateManifestValue(operand, env)
	if err != nil {
		return "", err
	}
	return manifestString(value), nil
}

func manifestOpRef(operator string, operand any, env map[string]any) (any, error) {
	path, ok := operand.(string)
	if !ok {
		return nil, fmt.Errorf("$ref requires a string path")
	}
	return manifestPathValue(env, path), nil
}

func manifestOpLiteral(operator string, operand any, env map[string]any) (any, error) {
	return operand, nil
}

func manifestOpCoalesce(operator string, operand any, env map[string]any) (any, error) {
	values, ok := operand.([]any)
	if !ok {
		return nil, fmt.Errorf("%s requires an array", operator)
	}
	for _, item := range values {
		value, err := evaluateManifestValue(item, env)
		if err != nil {
			return nil, err
		}
		if !manifestEmpty(value) {
			return value, nil
		}
	}
	return nil, nil
}

func manifestOpConcat(operator string, operand any, env map[string]any) (any, error) {
	values, err := manifestEvaluateArrayOperand(operator, operand, env)
	if err != nil {
		return nil, err
	}
	var result strings.Builder
	for _, value := range values {
		if value != nil {
			result.WriteString(manifestString(value))
		}
	}
	return result.String(), nil
}

func manifestOpConcatArrays(operator string, operand any, env map[string]any) (any, error) {
	values, err := manifestEvaluateArrayOperand(operator, operand, env)
	if err != nil {
		return nil, err
	}
	result := make([]any, 0)
	for _, value := range values {
		result = append(result, manifestArray(value)...)
	}
	return result, nil
}

func manifestIterationInput(operator string, operand any, env map[string]any) (map[string]any, []any, error) {
	spec, ok := operand.(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("%s requires an object", operator)
	}
	from, err := evaluateManifestValue(spec["from"], env)
	if err != nil {
		return nil, nil, err
	}
	return spec, manifestArray(from), nil
}

func manifestIterationAlias(spec map[string]any) string {
	alias := strings.TrimSpace(manifestString(spec["as"]))
	if alias == "" {
		return "item"
	}
	return alias
}

func manifestIterationEnv(env map[string]any, alias string, item any, index int) map[string]any {
	child := cloneManifestEnv(env)
	child[alias] = item
	child[alias+"Index"] = index
	return child
}

func manifestOpMap(operator string, operand any, env map[string]any) (any, error) {
	spec, items, err := manifestIterationInput(operator, operand, env)
	if err != nil {
		return nil, err
	}
	alias := manifestIterationAlias(spec)
	result := make([]any, 0, len(items))
	for index, item := range items {
		child := manifestIterationEnv(env, alias, item, index)
		mapped, err := evaluateManifestValue(spec["in"], child)
		if err != nil {
			return nil, err
		}
		if mapped != nil {
			result = append(result, mapped)
		}
	}
	return result, nil
}

func manifestOpFlatMap(operator string, operand any, env map[string]any) (any, error) {
	spec, items, err := manifestIterationInput(operator, operand, env)
	if err != nil {
		return nil, err
	}
	alias := manifestIterationAlias(spec)
	result := make([]any, 0, len(items))
	for index, item := range items {
		child := manifestIterationEnv(env, alias, item, index)
		mapped, err := evaluateManifestValue(spec["in"], child)
		if err != nil {
			return nil, err
		}
		result = append(result, manifestArray(mapped)...)
	}
	return result, nil
}

func manifestOpFilter(operator string, operand any, env map[string]any) (any, error) {
	spec, items, err := manifestIterationInput(operator, operand, env)
	if err != nil {
		return nil, err
	}
	alias := manifestIterationAlias(spec)
	result := make([]any, 0, len(items))
	for index, item := range items {
		child := manifestIterationEnv(env, alias, item, index)
		condition, err := evaluateManifestValue(spec["where"], child)
		if err != nil {
			return nil, err
		}
		if manifestTruthy(condition) {
			result = append(result, item)
		}
	}
	return result, nil
}

func manifestOpIndexObject(operator string, operand any, env map[string]any) (any, error) {
	spec, items, err := manifestIterationInput(operator, operand, env)
	if err != nil {
		return nil, err
	}
	alias := manifestIterationAlias(spec)
	prefixValue, err := evaluateManifestValue(spec["prefix"], env)
	if err != nil {
		return nil, err
	}
	prefix := manifestString(prefixValue)
	maxItems := len(items)
	if spec["max"] != nil {
		value, err := evaluateManifestValue(spec["max"], env)
		if err != nil {
			return nil, err
		}
		if configured := manifestInt(value); configured >= 0 && configured < maxItems {
			maxItems = configured
		}
	}
	result := make(map[string]any, maxItems)
	for index, item := range items[:maxItems] {
		child := manifestIterationEnv(env, alias, item, index)
		value, err := evaluateManifestValue(spec["value"], child)
		if err != nil {
			return nil, err
		}
		if value != nil && !manifestEmpty(value) {
			result[prefix+strconv.Itoa(index)] = value
		}
	}
	return result, nil
}

func manifestCollectionEdge(operator string, operand any, env map[string]any, last bool) (any, error) {
	value, err := evaluateManifestValue(operand, env)
	if err != nil {
		return nil, err
	}
	items := manifestArray(value)
	if len(items) == 0 {
		return nil, nil
	}
	if last {
		return items[len(items)-1], nil
	}
	return items[0], nil
}

func manifestOpFirst(operator string, operand any, env map[string]any) (any, error) {
	return manifestCollectionEdge(operator, operand, env, false)
}

func manifestOpLast(operator string, operand any, env map[string]any) (any, error) {
	return manifestCollectionEdge(operator, operand, env, true)
}

func manifestOpAt(operator string, operand any, env map[string]any) (any, error) {
	values, ok := operand.([]any)
	if !ok || len(values) != 2 {
		return nil, fmt.Errorf("$at requires [array, index]")
	}
	value, err := evaluateManifestValue(values[0], env)
	if err != nil {
		return nil, err
	}
	indexValue, err := evaluateManifestValue(values[1], env)
	if err != nil {
		return nil, err
	}
	items := manifestArray(value)
	index := manifestInt(indexValue)
	if index < 0 || index >= len(items) {
		return nil, nil
	}
	return items[index], nil
}

func manifestOpLen(operator string, operand any, env map[string]any) (any, error) {
	value, err := evaluateManifestValue(operand, env)
	if err != nil {
		return nil, err
	}
	switch typed := value.(type) {
	case []any:
		return len(typed), nil
	case map[string]any:
		return len(typed), nil
	case string:
		return len([]rune(typed)), nil
	default:
		return 0, nil
	}
}

func manifestPublicURL(operand any, env map[string]any, media bool) (any, error) {
	value, err := evaluateManifestValue(operand, env)
	return outbound.IsPublicMediaURL(manifestString(value), media), err
}

func manifestOpPublicHTTPSURL(operator string, operand any, env map[string]any) (any, error) {
	return manifestPublicURL(operand, env, false)
}

func manifestOpPublicMediaURL(operator string, operand any, env map[string]any) (any, error) {
	return manifestPublicURL(operand, env, true)
}

func manifestOpSum(operator string, operand any, env map[string]any) (any, error) {
	value, err := evaluateManifestValue(operand, env)
	if err != nil {
		return nil, err
	}
	items, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("$sum requires an array")
	}
	var total float64
	for _, item := range items {
		total += manifestFloat(item)
	}
	return normalizeManifestNumber(total), nil
}

func manifestOpCountMatches(operator string, operand any, env map[string]any) (any, error) {
	args, ok := operand.([]any)
	if !ok || len(args) != 2 {
		return nil, fmt.Errorf("$countMatches requires [text, literal pattern]")
	}
	pattern, ok := args[1].(string)
	if !ok || pattern == "" {
		return nil, fmt.Errorf("$countMatches requires a literal pattern")
	}
	match, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	value, err := evaluateManifestValue(args[0], env)
	if err != nil {
		return nil, err
	}
	text, _ := value.(string)
	return len(match.FindAllStringIndex(text, -1)), nil
}

func manifestOpSplit(operator string, operand any, env map[string]any) (any, error) {
	spec, ok := operand.([]any)
	if !ok || len(spec) != 2 {
		return nil, fmt.Errorf("$split requires [value, separator]")
	}
	value, err := evaluateManifestValue(spec[0], env)
	if err != nil {
		return nil, err
	}
	separator, err := evaluateManifestValue(spec[1], env)
	if err != nil {
		return nil, err
	}
	sep := manifestString(separator)
	if sep == "" {
		return nil, fmt.Errorf("$split separator must not be empty")
	}
	parts := strings.Split(manifestString(value), sep)
	result := make([]any, 0, len(parts))
	for _, part := range parts {
		result = append(result, part)
	}
	return result, nil
}

func manifestOpIf(operator string, operand any, env map[string]any) (any, error) {
	spec, ok := operand.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("$if requires an object")
	}
	condition, err := evaluateManifestValue(spec["condition"], env)
	if err != nil {
		return nil, err
	}
	if manifestTruthy(condition) {
		return evaluateManifestValue(spec["then"], env)
	}
	return evaluateManifestValue(spec["else"], env)
}

func manifestOpSwitch(operator string, operand any, env map[string]any) (any, error) {
	spec, ok := operand.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("$switch requires an object")
	}
	for _, rawCase := range manifestArray(spec["cases"]) {
		item, _ := rawCase.(map[string]any)
		when, err := evaluateManifestValue(item["when"], env)
		if err != nil {
			return nil, err
		}
		if manifestTruthy(when) {
			return evaluateManifestValue(item["then"], env)
		}
	}
	return evaluateManifestValue(spec["default"], env)
}

func manifestOpOmitEmpty(operator string, operand any, env map[string]any) (any, error) {
	value, err := evaluateManifestValue(operand, env)
	if err != nil || manifestEmpty(value) {
		return nil, err
	}
	return value, nil
}

func manifestOpLower(operator string, operand any, env map[string]any) (any, error) {
	text, err := manifestEvaluateTextOperand(operand, env)
	if err != nil {
		return nil, err
	}
	return strings.ToLower(text), nil
}

func manifestOpUpper(operator string, operand any, env map[string]any) (any, error) {
	text, err := manifestEvaluateTextOperand(operand, env)
	if err != nil {
		return nil, err
	}
	return strings.ToUpper(text), nil
}

func manifestOpTrim(operator string, operand any, env map[string]any) (any, error) {
	text, err := manifestEvaluateTextOperand(operand, env)
	if err != nil {
		return nil, err
	}
	return strings.TrimSpace(text), nil
}

func manifestOpToString(operator string, operand any, env map[string]any) (any, error) {
	return manifestEvaluateTextOperand(operand, env)
}

func manifestOpToInt(operator string, operand any, env map[string]any) (any, error) {
	value, err := evaluateManifestValue(operand, env)
	if err != nil {
		return nil, err
	}
	return manifestInt(value), nil
}

func manifestOpToFloat(operator string, operand any, env map[string]any) (any, error) {
	value, err := evaluateManifestValue(operand, env)
	if err != nil {
		return nil, err
	}
	parsed, ok := manifestFloatValue(value)
	if !ok {
		return nil, nil
	}
	return parsed, nil
}

func manifestOpToBool(operator string, operand any, env map[string]any) (any, error) {
	value, err := evaluateManifestValue(operand, env)
	if err != nil {
		return nil, err
	}
	return manifestTruthy(value), nil
}

func manifestOpDataMIME(operator string, operand any, env map[string]any) (any, error) {
	text, err := manifestEvaluateTextOperand(operand, env)
	if err != nil {
		return nil, err
	}
	return dataMIME(text), nil
}

func manifestOpDataPayload(operator string, operand any, env map[string]any) (any, error) {
	text, err := manifestEvaluateTextOperand(operand, env)
	if err != nil {
		return nil, err
	}
	return dataPayload(text), nil
}

func manifestOpJSON(operator string, operand any, env map[string]any) (any, error) {
	value, err := evaluateManifestValue(operand, env)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(value)
	return string(encoded), err
}

func manifestOpMerge(operator string, operand any, env map[string]any) (any, error) {
	values, err := manifestEvaluateArrayOperand(operator, operand, env)
	if err != nil {
		return nil, err
	}
	result := make(map[string]any)
	for _, value := range values {
		for key, entry := range manifestObject(value) {
			result[key] = entry
		}
	}
	return result, nil
}

func manifestOpSortByOrder(operator string, operand any, env map[string]any) (any, error) {
	value, err := evaluateManifestValue(operand, env)
	if err != nil {
		return nil, err
	}
	items := append([]any(nil), manifestArray(value)...)
	sort.SliceStable(items, func(i, j int) bool {
		return manifestInt(manifestPathValue(items[i], "order")) < manifestInt(manifestPathValue(items[j], "order"))
	})
	return items, nil
}

func manifestNumericOperands(operator string, operand any, env map[string]any) ([]any, error) {
	values, err := manifestEvaluateArrayOperand(operator, operand, env)
	if err != nil {
		return nil, err
	}
	if len(values) == 0 {
		return nil, fmt.Errorf("%s requires an array", operator)
	}
	return values, nil
}

func manifestOpAdd(operator string, operand any, env map[string]any) (any, error) {
	values, err := manifestNumericOperands(operator, operand, env)
	if err != nil {
		return nil, err
	}
	result := 0.0
	for _, value := range values {
		result += manifestFloat(value)
	}
	return normalizeManifestNumber(result), nil
}

func manifestOpMultiply(operator string, operand any, env map[string]any) (any, error) {
	values, err := manifestNumericOperands(operator, operand, env)
	if err != nil {
		return nil, err
	}
	result := 1.0
	for _, value := range values {
		result *= manifestFloat(value)
	}
	return normalizeManifestNumber(result), nil
}

func manifestOpDivide(operator string, operand any, env map[string]any) (any, error) {
	values, ok := operand.([]any)
	if !ok || len(values) == 0 {
		return nil, fmt.Errorf("%s requires an array", operator)
	}
	if len(values) != 2 {
		return nil, fmt.Errorf("$divide requires [numerator, denominator]")
	}
	evaluated, err := manifestEvaluateOperands(values, env)
	if err != nil {
		return nil, err
	}
	denom := manifestFloat(evaluated[1])
	if denom == 0 {
		return nil, fmt.Errorf("$divide denominator must not be zero")
	}
	return normalizeManifestNumber(manifestFloat(evaluated[0]) / denom), nil
}

func manifestOpMin(operator string, operand any, env map[string]any) (any, error) {
	values, err := manifestNumericOperands(operator, operand, env)
	if err != nil {
		return nil, err
	}
	result := math.Inf(1)
	for _, value := range values {
		result = math.Min(result, manifestFloat(value))
	}
	return normalizeManifestNumber(result), nil
}

func manifestOpMax(operator string, operand any, env map[string]any) (any, error) {
	values, err := manifestNumericOperands(operator, operand, env)
	if err != nil {
		return nil, err
	}
	result := math.Inf(-1)
	for _, value := range values {
		result = math.Max(result, manifestFloat(value))
	}
	return normalizeManifestNumber(result), nil
}

func manifestOpCeilStep(operator string, operand any, env map[string]any) (any, error) {
	values, ok := operand.([]any)
	if !ok || len(values) != 2 {
		return nil, fmt.Errorf("$ceilStep requires [value, step]")
	}
	value, err := evaluateManifestValue(values[0], env)
	if err != nil {
		return nil, err
	}
	step, err := evaluateManifestValue(values[1], env)
	if err != nil {
		return nil, err
	}
	stepValue := manifestFloat(step)
	if stepValue <= 0 {
		return nil, fmt.Errorf("$ceilStep step must be positive")
	}
	return normalizeManifestNumber(math.Ceil(manifestFloat(value)/stepValue) * stepValue), nil
}

func manifestComparisonOperands(operator string, operand any, env map[string]any) ([]any, error) {
	values, ok := operand.([]any)
	if !ok {
		return nil, fmt.Errorf("%s requires an array", operator)
	}
	return manifestEvaluateOperands(values, env)
}

func manifestComparePair(operator string, operand any, env map[string]any, predicate func(left, right any) bool) (any, error) {
	values, err := manifestComparisonOperands(operator, operand, env)
	if err != nil {
		return nil, err
	}
	if len(values) != 2 {
		return nil, fmt.Errorf("%s requires two operands", operator)
	}
	return predicate(values[0], values[1]), nil
}

func manifestJSONEqual(left, right any) bool {
	leftJSON, _ := json.Marshal(left)
	rightJSON, _ := json.Marshal(right)
	return string(leftJSON) == string(rightJSON)
}

func manifestOpEQ(operator string, operand any, env map[string]any) (any, error) {
	return manifestComparePair(operator, operand, env, manifestJSONEqual)
}

func manifestOpNE(operator string, operand any, env map[string]any) (any, error) {
	return manifestComparePair(operator, operand, env, func(left, right any) bool {
		return !manifestJSONEqual(left, right)
	})
}

func manifestOpGT(operator string, operand any, env map[string]any) (any, error) {
	return manifestComparePair(operator, operand, env, func(left, right any) bool {
		return manifestFloat(left) > manifestFloat(right)
	})
}

func manifestOpGTE(operator string, operand any, env map[string]any) (any, error) {
	return manifestComparePair(operator, operand, env, func(left, right any) bool {
		return manifestFloat(left) >= manifestFloat(right)
	})
}

func manifestOpLT(operator string, operand any, env map[string]any) (any, error) {
	return manifestComparePair(operator, operand, env, func(left, right any) bool {
		return manifestFloat(left) < manifestFloat(right)
	})
}

func manifestOpLTE(operator string, operand any, env map[string]any) (any, error) {
	return manifestComparePair(operator, operand, env, func(left, right any) bool {
		return manifestFloat(left) <= manifestFloat(right)
	})
}

func manifestOpIn(operator string, operand any, env map[string]any) (any, error) {
	values, err := manifestComparisonOperands(operator, operand, env)
	if err != nil {
		return nil, err
	}
	if len(values) != 2 {
		return nil, fmt.Errorf("%s requires two operands", operator)
	}
	for _, item := range manifestArray(values[1]) {
		if manifestJSONEqual(values[0], item) {
			return true, nil
		}
	}
	return false, nil
}

func manifestOpAnd(operator string, operand any, env map[string]any) (any, error) {
	values, err := manifestComparisonOperands(operator, operand, env)
	if err != nil {
		return nil, err
	}
	result := true
	for _, value := range values {
		result = result && manifestTruthy(value)
	}
	return result, nil
}

func manifestOpOr(operator string, operand any, env map[string]any) (any, error) {
	values, err := manifestComparisonOperands(operator, operand, env)
	if err != nil {
		return nil, err
	}
	result := false
	for _, value := range values {
		result = result || manifestTruthy(value)
	}
	return result, nil
}

func manifestOpNot(operator string, operand any, env map[string]any) (any, error) {
	value, err := evaluateManifestValue(operand, env)
	return !manifestTruthy(value), err
}

func interpolateManifestString(value string, env map[string]any) string {
	result := value
	for {
		start := strings.Index(result, "{{")
		if start < 0 {
			return result
		}
		endOffset := strings.Index(result[start+2:], "}}")
		if endOffset < 0 {
			return result
		}
		end := start + 2 + endOffset
		path := strings.TrimSpace(result[start+2 : end])
		result = result[:start] + manifestString(manifestPathValue(env, path)) + result[end+2:]
	}
}

func manifestPathValue(root any, path string) any {
	if strings.TrimSpace(path) == "" {
		return root
	}
	value := root
	for _, part := range strings.Split(strings.Trim(path, "."), ".") {
		switch current := value.(type) {
		case map[string]any:
			value = current[part]
		case []any:
			index, err := strconv.Atoi(part)
			if err != nil || index < 0 || index >= len(current) {
				return nil
			}
			value = current[index]
		default:
			return nil
		}
	}
	return value
}

func cloneManifestEnv(env map[string]any) map[string]any {
	result := make(map[string]any, len(env)+2)
	for key, value := range env {
		result[key] = value
	}
	return result
}

func manifestArray(value any) []any {
	if value == nil {
		return nil
	}
	if items, ok := value.([]any); ok {
		return items
	}
	return []any{value}
}

func manifestObject(value any) map[string]any {
	result, _ := value.(map[string]any)
	return result
}

func manifestEmpty(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(typed) == ""
	case []any:
		return len(typed) == 0
	case map[string]any:
		return len(typed) == 0
	default:
		return false
	}
}

func manifestTruthy(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		normalized := strings.ToLower(strings.TrimSpace(typed))
		return normalized != "" && normalized != "false" && normalized != "0" && normalized != "no" && normalized != "null"
	case float64:
		return typed != 0
	case float32:
		return typed != 0
	case int:
		return typed != 0
	case int64:
		return typed != 0
	case []any:
		return len(typed) > 0
	case map[string]any:
		return len(typed) > 0
	default:
		return true
	}
}

func manifestString(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case json.Number:
		return typed.String()
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(typed), 'f', -1, 32)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case bool:
		return strconv.FormatBool(typed)
	default:
		encoded, _ := json.Marshal(value)
		return string(encoded)
	}
}

func manifestFloat(value any) float64 {
	parsed, _ := manifestFloatValue(value)
	return parsed
}

func manifestFloatValue(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case json.Number:
		result, err := typed.Float64()
		return result, err == nil
	case string:
		result, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return result, err == nil
	default:
		return 0, false
	}
}

func manifestInt(value any) int {
	return int(manifestFloat(value))
}

func normalizeManifestNumber(value float64) any {
	if math.Trunc(value) == value {
		return int(value)
	}
	return value
}
