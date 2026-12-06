package activity

// Activity 结构体用于表示活动信息。
type Activity struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Capacity int    `json:"capacity"`
	Open     bool   `json:"open"`
}

// ActivityChanges 结构体用于传递要被修改的活动
type ActivityChanges struct {
	Name     *string
	Capacity *int
	Open     *bool
}
