package schemas

type HoldMode uint8

const (
	HoldNone HoldMode = iota
	HoldDrop
	HoldCache
)

type HoldStatus struct {
	Mode          HoldMode
	CompletedData []byte
}
