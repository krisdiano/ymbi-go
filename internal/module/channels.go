package module

type VirtualChannel struct {
	Name    string
	Type    string
	Exclude string
}

func VirtualChannels() [2]VirtualChannel {
	return [2]VirtualChannel{
		{Name: "SO", Type: "so", Exclude: "京东"},
		{Name: "SI", Type: "si", Exclude: "京东（SO）"},
	}
}

func Excluded(scope string) string {
	for _, ch := range VirtualChannels() {
		if scope == ch.Type {
			return ch.Exclude
		}
	}
	return ""
}
