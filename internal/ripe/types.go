package ripe

// Attribute is one name/value line of a RIPE object.
type Attribute struct {
	Name    string
	Value   string
	Comment string
}

// Object is a RIPE Database object. Attribute order is significant.
type Object struct {
	Type       string
	Source     string
	Attributes []Attribute
	PrimaryKey []Attribute
	// Warnings are the Warning severity messages of the answer, with their arguments filled in. A read, create or update fills them.
	Warnings []Message
}

type wireObjects struct {
	Object []wireObject `json:"object"`
}

type wireRequest struct {
	Objects wireObjects `json:"objects"`
}

type wireBody struct {
	Objects       wireObjects `json:"objects"`
	ErrorMessages struct {
		ErrorMessage []wireMessage `json:"errormessage"`
	} `json:"errormessages"`
}

type wireObject struct {
	Type       string     `json:"type,omitempty"`
	Source     wireSource `json:"source"`
	PrimaryKey *wireAttrs `json:"primary-key,omitempty"`
	Attributes wireAttrs  `json:"attributes"`
}

type wireSource struct {
	ID string `json:"id"`
}

type wireAttrs struct {
	Attribute []wireAttr `json:"attribute"`
}

type wireAttr struct {
	Name    string `json:"name"`
	Value   string `json:"value"`
	Comment string `json:"comment,omitempty"`
}

type wireMessage struct {
	Severity string `json:"severity"`
	Text     string `json:"text"`
	// Attribute names the attribute that the message is about.
	Attribute *struct {
		Name string `json:"name"`
	} `json:"attribute"`
	Args []struct {
		Value string `json:"value"`
	} `json:"args"`
}

func toWireAttrs(in []Attribute) []wireAttr {
	out := make([]wireAttr, len(in))
	for i, a := range in {
		out[i] = wireAttr(a)
	}
	return out
}

func fromWireAttrs(in []wireAttr) []Attribute {
	out := make([]Attribute, len(in))
	for i, a := range in {
		out[i] = Attribute(a)
	}
	return out
}
