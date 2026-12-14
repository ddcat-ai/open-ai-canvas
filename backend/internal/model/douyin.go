package model

import "time"

type DouyinVideo struct {
	Playable  bool     `gorm:"-" json:"playable"`
	Board     int      `gorm:"primaryKey;autoIncrement:false" json:"board"`
	ID        string   `gorm:"primaryKey;size:64" json:"item_id"`
	Rank      int      `json:"rank"`
	Title     string   `json:"item_title"`
	Nick      string   `json:"nick_name"`
	Cover     string   `json:"item_cover_url"`
	Avatar    string   `json:"avatar_url"`
	VideoURL  string   `json:"-"`
	Fans      *int64   `json:"fans_cnt"`
	Plays     *int64   `json:"play_cnt"`
	Likes     *int64   `json:"like_cnt"`
	Rate      *float64 `json:"like_rate"`
	Published *int64   `json:"publish_time"`
	Duration  int64    `json:"item_duration"`
	Industry  string   `json:"industry"`
	Reviewed  bool     `json:"-"`
	Tag       string   `json:"tag"`
	Collected int64    `json:"collected"`
}
type DouyinSetting struct {
	IntervalHours int `gorm:"default:24"`
	ID            int
	MaxPages      int
	Auto          bool
	Board         int
	NextAt        int64
	Lease         int64
	Token         string `json:"-"`
}
type DouyinCall struct {
	ID        string `gorm:"primaryKey"`
	Board     int
	Page      int
	CreatedAt time.Time
	Status    string
	Count     int
	Problem   string
	Automatic bool
}
type DouyinPoint struct {
	ID        string   `gorm:"primaryKey;size:64" json:"-"`
	Collected int64    `gorm:"primaryKey;autoIncrement:false" json:"at"`
	Plays     *int64   `json:"plays"`
	Likes     *int64   `json:"likes"`
	Rate      *float64 `json:"rate"`
	Fans      *int64   `json:"fans"`
}
type DouyinTrend struct {
	ID      string `gorm:"primaryKey;size:64"`
	Payload string
	NextAt  int64
}
