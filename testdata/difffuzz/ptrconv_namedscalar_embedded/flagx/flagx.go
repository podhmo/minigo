package flagx

type boolValue bool
type stringValue string

func DirectBool(p *bool, v bool) {
	*(*boolValue)(p) = boolValue(v)
}

func DirectString(p *string, v string) {
	*(*stringValue)(p) = stringValue(v)
}
