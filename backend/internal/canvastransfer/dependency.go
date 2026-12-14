package canvastransfer

import "fmt"

// DependencyError 将可定位信息与内部原因分开，HTTP 层只能投影已分类的安全业务提示。
type DependencyError struct {
	Path       string
	NodeID     string
	ResourceID string
	Label      string
	Cause      error
}

func (e *DependencyError) Error() string {
	return fmt.Sprintf("%s 的媒体不可导出：%v", e.Path, e.Cause)
}
func (e *DependencyError) Unwrap() error { return e.Cause }
