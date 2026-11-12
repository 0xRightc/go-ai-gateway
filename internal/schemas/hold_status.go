package schemas

type HoldMode uint8

const (
	HoldPending HoldMode = iota
	HoldNone
	HoldDrop
	HoldCache
)

type HoldStatus struct {
	Mode          HoldMode
	CompletedData []byte
}
