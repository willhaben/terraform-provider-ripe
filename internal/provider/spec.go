package provider

// AttrSpec describes one attribute of a RIPE object type.
type AttrSpec struct {
	// RipeName is the attribute name in the RIPE Database, for example "mnt-by".
	RipeName string
	// TfName is the Terraform attribute name, for example "mnt_by".
	TfName string
	// Required is true when the template requirement is MANDATORY.
	Required bool
	// Multiple is true when the template cardinality is MULTIPLE.
	Multiple bool
	// PrimaryKey is true when the attribute is part of the primary key.
	PrimaryKey bool
	// Computed is true when the server sets the value (template requirement GENERATED).
	Computed bool
	// Sensitive is true when the value must not show in output. Overrides set it.
	Sensitive bool
}

// ObjectSpec describes one RIPE object type.
type ObjectSpec struct {
	// RipeType is the RIPE object type, for example "aut-num".
	RipeType string
	// TfType is the Terraform resource type, for example "ripe_aut_num".
	TfType string
	// Attrs are the attributes in template order. The provider writes them in this order.
	Attrs []AttrSpec
}
