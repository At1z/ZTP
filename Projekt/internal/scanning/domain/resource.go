// Package domain holds the scanning model: infrastructure resources read from IaC files
// and the security rules checked against them.
package domain

// Resource is one infrastructure resource read from an IaC file.
// It does not depend on the file format, so rules work for every parser.
type Resource struct {
	Type string // e.g. aws_s3_bucket
	Name string // e.g. logs
	File string // path within the repository, e.g. modules/storage/main.tf
	Line int    // line where the resource starts
	Body
}

// Address identifies the resource within the repository's configuration, e.g. aws_s3_bucket.logs.
func (r Resource) Address() string { return r.Type + "." + r.Name }

// Body is the configuration of a resource or of a nested block.
type Body struct {
	Attributes map[string]Value
	Blocks     []Block // in file order
}

// Attribute returns the value of a set attribute. An attribute that is not set reports false;
// an attribute set to a value the scanner cannot compute reports Unknown.
func (b Body) Attribute(name string) (Value, bool) {
	v, ok := b.Attributes[name]
	return v, ok
}

// NestedBlocks returns the nested blocks of the given type, e.g. ingress, in file order.
func (b Body) NestedBlocks(blockType string) []Block {
	var found []Block
	for _, nb := range b.Blocks {
		if nb.Type == blockType {
			found = append(found, nb)
		}
	}
	return found
}

// Block is a nested block of a resource, e.g. ingress { ... }.
type Block struct {
	Type string
	Line int
	Body
}
