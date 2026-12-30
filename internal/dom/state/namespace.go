package state

// Nodes and attributes hold short names in place of namespace URLs.
var namespaceNames = map[string]string{
	"http://www.w3.org/1999/xhtml":         "",
	"http://www.w3.org/2000/svg":           "svg",
	"http://www.w3.org/1998/Math/MathML":   "math",
	"http://www.w3.org/1999/xlink":         "xlink",
	"http://www.w3.org/2000/xmlns/":        "xmlns",
	"http://www.w3.org/XML/1998/namespace": "xml",
}

// LookupNamespace reports whether a URI has a known short name.
func LookupNamespace(uri string) (string, bool) {
	name, ok := namespaceNames[uri]
	return name, ok
}

// NamespaceName is the short name nodes hold for a namespace, or the
// namespace itself when it has none.
func NamespaceName(uri string) string {
	if name, ok := LookupNamespace(uri); ok {
		return name
	}
	return uri
}

// NamespaceURI is the namespace a node's short name stands for.
func NamespaceURI(name string) any {
	if name == "none" {
		return nil
	}
	for uri, short := range namespaceNames {
		if short == name {
			return uri
		}
	}
	return name
}
