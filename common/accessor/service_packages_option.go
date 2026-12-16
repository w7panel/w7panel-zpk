package accessor

type ServicePackage struct {
	Id           int  `json:"id"`
	Month        int  `json:"month"`
	Price        int  `json:"price"`
	IsEnable     int  `json:"enabled"`
	IsGift       bool `json:"is_gift"`
	DisplayOrder int  `json:"displayorder"`
}

type ServicePackagesOption struct {
	List []ServicePackage `json:"list"`
}
