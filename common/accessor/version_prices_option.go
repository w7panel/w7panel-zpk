package accessor

type VersionPriceInfo struct {
	Id         int   `json:"id"`
	Price      int64 `json:"price"`
	Version    int64 `json:"version"`
	CreateTime int64 `json:"create_time"`
}

type VersionPricesOption struct {
	List []VersionPriceInfo `json:"list"`
}
