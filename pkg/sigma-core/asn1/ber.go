package asn1

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
)

// ASN.1 BER Tag Classes
const (
	TagClassUniversal   = 0x00
	TagClassApplication = 0x40
	TagClassContext     = 0x80
	TagClassPrivate     = 0xC0
)

// ASN.1 BER Tag Types
const (
	TagTypePrimitive   = 0x00
	TagTypeConstructed = 0x20
)

// Universal Tag Numbers
const (
	TagBoolean          = 0x01
	TagInteger          = 0x02
	TagBitString        = 0x03
	TagOctetString      = 0x04
	TagNull             = 0x05
	TagOID              = 0x06
	TagObjectDescriptor = 0x07
	TagExternal         = 0x08
	TagReal             = 0x09
	TagEnumerated       = 0x0A
	TagEmbeddedPDV      = 0x0B
	TagUTF8String       = 0x0C
	TagRelativeOID      = 0x0D
	TagSequence         = 0x10
	TagSet              = 0x11
	TagNumericString    = 0x12
	TagPrintableString  = 0x13
	TagT61String        = 0x14
	TagVideotexString   = 0x15
	TagIA5String        = 0x16
	TagUTCTime          = 0x17
	TagGeneralizedTime  = 0x18
	TagGraphicString    = 0x19
	TagVisibleString    = 0x1A
	TagGeneralString    = 0x1B
	TagUniversalString  = 0x1C
	TagBMPString        = 0x1E
)

// Tag represents an ASN.1 tag
type Tag struct {
	Class  int
	Type   int
	Number int
}

// String returns string representation of tag
func (t Tag) String() string {
	classStr := []string{"UNIV", "APPL", "CONT", "PRIV"}[t.Class>>6]
	typeStr := "PRIM"
	if t.Type == TagTypeConstructed {
		typeStr = "CONS"
	}
	return fmt.Sprintf("[%s %s %d]", classStr, typeStr, t.Number)
}

// ParseTag parses a tag from a byte slice
func ParseTag(data []byte) (Tag, int, error) {
	if len(data) == 0 {
		return Tag{}, 0, errors.New("empty data")
	}

	first := data[0]
	tag := Tag{
		Class:  int(first & 0xC0),
		Type:   int(first & 0x20),
		Number: int(first & 0x1F),
	}

	offset := 1
	if tag.Number == 0x1F {
		// Long form tag number
		tag.Number = 0
		for offset < len(data) {
			b := data[offset]
			tag.Number = (tag.Number << 7) | int(b&0x7F)
			offset++
			if (b & 0x80) == 0 {
				break
			}
		}
		if offset >= len(data) && (data[offset-1]&0x80) != 0 {
			return Tag{}, 0, errors.New("truncated long form tag")
		}
	}

	return tag, offset, nil
}

// EncodeTag encodes a tag to bytes
func EncodeTag(tag Tag) []byte {
	var buf []byte

	first := byte(tag.Class | tag.Type)
	if tag.Number <= 0x1E {
		first |= byte(tag.Number)
		buf = []byte{first}
	} else {
		first |= 0x1F
		buf = []byte{first}
		// Encode number in base-128
		var numBytes []byte
		n := tag.Number
		for n > 0 {
			numBytes = append([]byte{byte(n & 0x7F)}, numBytes...)
			n >>= 7
		}
		for i := 0; i < len(numBytes)-1; i++ {
			numBytes[i] |= 0x80
		}
		buf = append(buf, numBytes...)
	}

	return buf
}

// Length encoding/decoding

// ParseLength parses BER length from data
func ParseLength(data []byte) (int, int, error) {
	if len(data) == 0 {
		return 0, 0, errors.New("empty data for length")
	}

	first := data[0]
	if (first & 0x80) == 0 {
		// Short form
		return int(first), 1, nil
	}

	// Long form
	numBytes := int(first & 0x7F)
	if numBytes == 0 {
		return 0, 0, errors.New("indefinite length not supported")
	}
	if numBytes > 4 {
		return 0, 0, errors.New("length too long")
	}
	if len(data) < 1+numBytes {
		return 0, 0, errors.New("truncated length")
	}

	length := 0
	for i := 0; i < numBytes; i++ {
		length = (length << 8) | int(data[1+i])
	}

	return length, 1 + numBytes, nil
}

// EncodeLength encodes a length to bytes
func EncodeLength(length int) []byte {
	if length < 0x80 {
		return []byte{byte(length)}
	}

	var buf []byte
	for length > 0 {
		buf = append([]byte{byte(length & 0xFF)}, buf...)
		length >>= 8
	}

	// Add length prefix
	return append([]byte{byte(0x80 | len(buf))}, buf...)
}

// BER Element
type Element struct {
	Tag      Tag
	Length   int
	Value    []byte
	Children []*Element
	Offset   int // Offset in original data
}

// ParseElement parses a single BER element
func ParseElement(data []byte) (*Element, int, error) {
	if len(data) == 0 {
		return nil, 0, errors.New("empty data")
	}

	offset := 0

	// Parse tag
	tag, tagLen, err := ParseTag(data[offset:])
	if err != nil {
		return nil, 0, err
	}
	offset += tagLen

	// Parse length
	length, lenLen, err := ParseLength(data[offset:])
	if err != nil {
		return nil, 0, err
	}
	offset += lenLen

	// Check bounds
	if offset+length > len(data) {
		return nil, 0, errors.New("element exceeds data length")
	}

	value := data[offset : offset+length]
	offset += length

	elem := &Element{
		Tag:    tag,
		Length: length,
		Value:  value,
		Offset: offset - length - lenLen - tagLen,
	}

	// Parse children if constructed
	if tag.Type == TagTypeConstructed && len(value) > 0 {
		children, _, err := ParseElements(value)
		if err != nil {
			log.Warn().Err(err).Msg("failed to parse constructed element children")
		} else {
			elem.Children = children
		}
	}

	return elem, offset, nil
}

// ParseElements parses multiple BER elements
func ParseElements(data []byte) ([]*Element, int, error) {
	var elements []*Element
	offset := 0

	for offset < len(data) {
		elem, consumed, err := ParseElement(data[offset:])
		if err != nil {
			return nil, offset, err
		}
		elements = append(elements, elem)
		offset += consumed
	}

	return elements, offset, nil
}

// MarshalElement marshals an element to bytes
func MarshalElement(elem *Element) []byte {
	var buf bytes.Buffer

	// Tag
	buf.Write(EncodeTag(elem.Tag))

	// Length
	if elem.Children != nil && len(elem.Children) > 0 {
		// Constructed - marshal children first
		var childrenBuf bytes.Buffer
		for _, child := range elem.Children {
			childrenBuf.Write(MarshalElement(child))
		}
		elem.Value = childrenBuf.Bytes()
		elem.Length = len(elem.Value)
	} else {
		// Primitive (or empty constructed) - length derives from the value
		elem.Length = len(elem.Value)
	}

	buf.Write(EncodeLength(elem.Length))

	// Value
	if elem.Length > 0 {
		buf.Write(elem.Value)
	}

	return buf.Bytes()
}

// Primitive value encoding/decoding

// EncodeBoolean encodes a boolean
func EncodeBoolean(value bool) []byte {
	if value {
		return []byte{0x01}
	}
	return []byte{0x00}
}

// DecodeBoolean decodes a boolean
func DecodeBoolean(data []byte) (bool, error) {
	if len(data) != 1 {
		return false, errors.New("boolean must be 1 byte")
	}
	return data[0] != 0, nil
}

// EncodeInteger encodes an integer (signed)
func EncodeInteger(value int64) []byte {
	if value == 0 {
		return []byte{0x00}
	}

	var buf []byte
	neg := value < 0
	if neg {
		value = -value
	}

	for value > 0 {
		buf = append([]byte{byte(value & 0xFF)}, buf...)
		value >>= 8
	}

	// Ensure sign bit is correct
	if !neg && (buf[0]&0x80) != 0 {
		buf = append([]byte{0x00}, buf...)
	} else if neg {
		// Two's complement
		for i := range buf {
			buf[i] = ^buf[i]
		}
		// Add 1
		carry := 1
		for i := len(buf) - 1; i >= 0; i-- {
			sum := int(buf[i]) + carry
			buf[i] = byte(sum)
			carry = sum >> 8
		}
		if carry > 0 {
			buf = append([]byte{0xFF}, buf...)
		}
	}

	return buf
}

// DecodeInteger decodes an integer (signed)
func DecodeInteger(data []byte) (int64, error) {
	if len(data) == 0 {
		return 0, errors.New("empty integer")
	}

	neg := (data[0] & 0x80) != 0
	var value int64

	if neg {
		// Two's complement negative
		// Invert bytes
		inverted := make([]byte, len(data))
		for i := range data {
			inverted[i] = ^data[i]
		}
		// Add 1
		carry := 1
		for i := len(inverted) - 1; i >= 0; i-- {
			sum := int(inverted[i]) + carry
			inverted[i] = byte(sum)
			carry = sum >> 8
		}
		for _, b := range inverted {
			value = (value << 8) | int64(b)
		}
		value = -value
	} else {
		for _, b := range data {
			value = (value << 8) | int64(b)
		}
	}

	return value, nil
}

// EncodeOctetString encodes an octet string
func EncodeOctetString(data []byte) []byte {
	return data
}

// DecodeOctetString decodes an octet string
func DecodeOctetString(data []byte) ([]byte, error) {
	return data, nil
}

// EncodeNull encodes a NULL value
func EncodeNull() []byte {
	return []byte{}
}

// EncodeOID encodes an Object Identifier
func EncodeOID(oid string) ([]byte, error) {
	parts := strings.Split(oid, ".")
	if len(parts) < 2 {
		return nil, errors.New("OID must have at least two components")
	}

	first, _ := strconv.Atoi(parts[0])
	second, _ := strconv.Atoi(parts[1])

	var buf []byte
	// First two components: 40*first + second
	buf = append(buf, byte(first*40+second))

	for i := 2; i < len(parts); i++ {
		val, _ := strconv.Atoi(parts[i])
		// Encode in base-128
		var component []byte
		v := val
		for v > 0 {
			component = append([]byte{byte(v & 0x7F)}, component...)
			v >>= 7
		}
		if len(component) == 0 {
			component = []byte{0x00}
		}
		for j := 0; j < len(component)-1; j++ {
			component[j] |= 0x80
		}
		buf = append(buf, component...)
	}

	return buf, nil
}

// DecodeOID decodes an Object Identifier
func DecodeOID(data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New("empty OID")
	}

	var parts []int

	// First byte: 40*first + second
	first := data[0]
	parts = append(parts, int(first/40))
	parts = append(parts, int(first%40))

	offset := 1
	for offset < len(data) {
		val := 0
		for offset < len(data) {
			b := data[offset]
			val = (val << 7) | int(b&0x7F)
			offset++
			if (b & 0x80) == 0 {
				break
			}
		}
		parts = append(parts, val)
	}

	var sb strings.Builder
	for i, p := range parts {
		if i > 0 {
			sb.WriteString(".")
		}
		sb.WriteString(strconv.Itoa(p))
	}

	return sb.String(), nil
}

// EncodeUTCTime encodes UTCTime (YYMMDDhhmmssZ)
func EncodeUTCTime(t time.Time) []byte {
	return []byte(t.UTC().Format("060102150405Z"))
}

// DecodeUTCTime decodes UTCTime
func DecodeUTCTime(data []byte) (time.Time, error) {
	s := string(data)
	t, err := time.Parse("060102150405Z", s)
	if err != nil {
		// Try without Z
		t, err = time.Parse("060102150405", s)
	}
	return t, err
}

// EncodeGeneralizedTime encodes GeneralizedTime (YYYYMMDDhhmmssZ)
func EncodeGeneralizedTime(t time.Time) []byte {
	return []byte(t.UTC().Format("20060102150405Z"))
}

// DecodeGeneralizedTime decodes GeneralizedTime
func DecodeGeneralizedTime(data []byte) (time.Time, error) {
	s := string(data)
	t, err := time.Parse("20060102150405Z", s)
	if err != nil {
		t, err = time.Parse("20060102150405", s)
	}
	return t, err
}

// EncodeEnumerated encodes an enumerated value
func EncodeEnumerated(value int64) []byte {
	return EncodeInteger(value)
}

// DecodeEnumerated decodes an enumerated value
func DecodeEnumerated(data []byte) (int64, error) {
	return DecodeInteger(data)
}

// Helper functions for structured encoding

// MakeSequence creates a SEQUENCE element
func MakeSequence(children []*Element) *Element {
	return &Element{
		Tag:      Tag{Class: TagClassUniversal, Type: TagTypeConstructed, Number: TagSequence},
		Children: children,
	}
}

// MakeSequenceOf creates a SEQUENCE OF element
func MakeSequenceOf(children []*Element) *Element {
	return MakeSequence(children)
}

// MakeSet creates a SET element
func MakeSet(children []*Element) *Element {
	return &Element{
		Tag:      Tag{Class: TagClassUniversal, Type: TagTypeConstructed, Number: TagSet},
		Children: children,
	}
}

// MakeContextTag creates a context-specific tag wrapper
func MakeContextTag(number int, child *Element) *Element {
	return &Element{
		Tag:      Tag{Class: TagClassContext, Type: TagTypeConstructed, Number: number},
		Children: []*Element{child},
	}
}

// MakeContextPrimitive creates a context-specific primitive tag
func MakeContextPrimitive(number int, value []byte) *Element {
	return &Element{
		Tag:   Tag{Class: TagClassContext, Type: TagTypePrimitive, Number: number},
		Value: value,
	}
}

// MakeApplicationTag creates an application-specific tag
func MakeApplicationTag(number int, child *Element) *Element {
	return &Element{
		Tag:      Tag{Class: TagClassApplication, Type: TagTypeConstructed, Number: number},
		Children: []*Element{child},
	}
}

// Visitor pattern for element traversal

// Visitor interface for element traversal
type Visitor interface {
	VisitEnter(*Element) bool
	VisitLeave(*Element)
}

// Walk walks the element tree with a visitor
func Walk(elem *Element, v Visitor) {
	if !v.VisitEnter(elem) {
		return
	}
	for _, child := range elem.Children {
		Walk(child, v)
	}
	v.VisitLeave(elem)
}

// FindElement finds an element by tag
func FindElement(root *Element, tag Tag) *Element {
	var found *Element
	Walk(root, &findVisitor{target: tag, found: &found})
	return found
}

type findVisitor struct {
	target Tag
	found  **Element
}

func (v *findVisitor) VisitEnter(e *Element) bool {
	if e.Tag == v.target {
		*v.found = e
		return false
	}
	return true
}

func (v *findVisitor) VisitLeave(e *Element) {}

// FindElements finds all elements matching tag
func FindElements(root *Element, tag Tag) []*Element {
	var results []*Element
	Walk(root, &findAllVisitor{target: tag, results: &results})
	return results
}

type findAllVisitor struct {
	target  Tag
	results *[]*Element
}

func (v *findAllVisitor) VisitEnter(e *Element) bool {
	if e.Tag == v.target {
		*v.results = append(*v.results, e)
	}
	return true
}

func (v *findAllVisitor) VisitLeave(e *Element) {}

// ParseBER parses BER data from a reader
func ParseBER(r io.Reader) ([]*Element, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	elements, _, err := ParseElements(data)
	return elements, err
}

// MarshalBER marshals elements to a writer
func MarshalBER(w io.Writer, elements []*Element) error {
	for _, elem := range elements {
		_, err := w.Write(MarshalElement(elem))
		if err != nil {
			return err
		}
	}
	return nil
}

// Struct tag parsing for automatic marshal/unmarshal

// FieldTag represents parsed struct tag
type FieldTag struct {
	Tag       Tag
	Optional  bool
	OmitEmpty bool
	Default   string
}

// ParseFieldTag parses struct field tag
// Format: `asn1:"tag:0,context,optional,default=value"`
func ParseFieldTag(tagStr string) (FieldTag, error) {
	ft := FieldTag{}

	// Default to universal OCTET STRING
	ft.Tag = Tag{Class: TagClassUniversal, Type: TagTypePrimitive, Number: TagOctetString}

	if tagStr == "" {
		return ft, nil
	}

	parts := strings.Split(tagStr, ",")
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "optional" {
			ft.Optional = true
		} else if part == "omitempty" {
			ft.OmitEmpty = true
		} else if strings.HasPrefix(part, "default=") {
			ft.Default = strings.TrimPrefix(part, "default=")
		} else if strings.HasPrefix(part, "tag:") {
			tagSpec := strings.TrimPrefix(part, "tag:")
			tagParts := strings.Split(tagSpec, ",")
			if len(tagParts) > 0 {
				num, _ := strconv.Atoi(tagParts[0])
				ft.Tag.Number = num
			}
			if len(tagParts) > 1 {
				switch strings.ToLower(tagParts[1]) {
				case "universal":
					ft.Tag.Class = TagClassUniversal
				case "application":
					ft.Tag.Class = TagClassApplication
				case "context":
					ft.Tag.Class = TagClassContext
				case "private":
					ft.Tag.Class = TagClassPrivate
				}
			}
			if len(tagParts) > 2 {
				switch strings.ToLower(tagParts[2]) {
				case "primitive":
					ft.Tag.Type = TagTypePrimitive
				case "constructed":
					ft.Tag.Type = TagTypeConstructed
				}
			}
		}
	}

	return ft, nil
}

// MarshalStruct marshals a struct to BER using reflection
func MarshalStruct(v interface{}) ([]byte, error) {
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Ptr {
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return nil, errors.New("value must be a struct")
	}

	rt := rv.Type()
	var elements []*Element

	for i := 0; i < rv.NumField(); i++ {
		field := rv.Field(i)
		sf := rt.Field(i)

		// Skip unexported fields
		if !field.CanInterface() {
			continue
		}

		// Parse tag
		tagStr := sf.Tag.Get("asn1")
		ft, err := ParseFieldTag(tagStr)
		if err != nil {
			return nil, err
		}

		// Check optional/omitempty
		if ft.Optional && field.IsZero() {
			continue
		}
		if ft.OmitEmpty && field.IsZero() {
			continue
		}

		// Marshal field value
		elem, err := marshalValue(field, ft.Tag)
		if err != nil {
			return nil, fmt.Errorf("field %s: %w", sf.Name, err)
		}

		elements = append(elements, elem)
	}

	return MarshalElement(MakeSequence(elements)), nil
}

// marshalValue marshals a single value to BER element
func marshalValue(v reflect.Value, tag Tag) (*Element, error) {
	// Handle pointers
	if v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return nil, errors.New("nil pointer")
		}
		return marshalValue(v.Elem(), tag)
	}

	switch v.Kind() {
	case reflect.Bool:
		return &Element{Tag: tag, Value: EncodeBoolean(v.Bool())}, nil

	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return &Element{Tag: tag, Value: EncodeInteger(v.Int())}, nil

	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return &Element{Tag: tag, Value: EncodeInteger(int64(v.Uint()))}, nil

	case reflect.String:
		return &Element{Tag: tag, Value: []byte(v.String())}, nil

	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			// []byte -> OCTET STRING
			return &Element{Tag: tag, Value: v.Bytes()}, nil
		}
		// Sequence of elements
		var children []*Element
		for j := 0; j < v.Len(); j++ {
			child, err := marshalValue(v.Index(j), Tag{Class: TagClassUniversal, Type: TagTypePrimitive, Number: TagOctetString})
			if err != nil {
				return nil, err
			}
			children = append(children, child)
		}
		return MakeSequenceOf(children), nil

	case reflect.Struct:
		// Nested struct
		data, err := MarshalStruct(v.Interface())
		if err != nil {
			return nil, err
		}
		// Parse as sequence
		elements, _, err := ParseElements(data)
		if err != nil {
			return nil, err
		}
		if len(elements) == 1 {
			elements[0].Tag = tag
			return elements[0], nil
		}
		return MakeSequence(elements), nil

	case reflect.Map:
		// Not supported directly
		return nil, errors.New("map not supported")

	default:
		return nil, fmt.Errorf("unsupported type: %v", v.Kind())
	}
}

// UnmarshalStruct unmarshals BER to a struct using reflection
func UnmarshalStruct(data []byte, v interface{}) error {
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Ptr || rv.Elem().Kind() != reflect.Struct {
		return errors.New("value must be a pointer to struct")
	}

	// Parse top-level sequence
	elements, _, err := ParseElements(data)
	if err != nil {
		return err
	}

	if len(elements) != 1 || elements[0].Tag.Number != TagSequence {
		return errors.New("top-level must be a SEQUENCE")
	}

	return unmarshalSequence(elements[0], rv.Elem())
}

func unmarshalSequence(seq *Element, rv reflect.Value) error {
	rt := rv.Type()

	// Build field map by tag
	fieldMap := make(map[int]int) // tag number -> field index
	for i := 0; i < rt.NumField(); i++ {
		sf := rt.Field(i)
		tagStr := sf.Tag.Get("asn1")
		ft, err := ParseFieldTag(tagStr)
		if err != nil {
			return err
		}
		if ft.Tag.Class == TagClassContext {
			fieldMap[ft.Tag.Number] = i
		}
	}

	// Process children
	for _, child := range seq.Children {
		if child.Tag.Class != TagClassContext {
			continue
		}

		fieldIdx, ok := fieldMap[child.Tag.Number]
		if !ok {
			continue // Unknown field, skip
		}

		field := rv.Field(fieldIdx)
		if !field.CanSet() {
			continue
		}

		if err := unmarshalValue(child, field); err != nil {
			return fmt.Errorf("field %s: %w", rt.Field(fieldIdx).Name, err)
		}
	}

	return nil
}

func unmarshalValue(elem *Element, v reflect.Value) error {
	// Handle pointers
	if v.Kind() == reflect.Ptr {
		if v.IsNil() {
			v.Set(reflect.New(v.Type().Elem()))
		}
		return unmarshalValue(elem, v.Elem())
	}

	switch v.Kind() {
	case reflect.Bool:
		val, err := DecodeBoolean(elem.Value)
		if err != nil {
			return err
		}
		v.SetBool(val)

	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		val, err := DecodeInteger(elem.Value)
		if err != nil {
			return err
		}
		v.SetInt(val)

	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		val, err := DecodeInteger(elem.Value)
		if err != nil {
			return err
		}
		v.SetUint(uint64(val))

	case reflect.String:
		v.SetString(string(elem.Value))

	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			// []byte
			v.SetBytes(elem.Value)
		} else {
			// Sequence of elements
			slice := reflect.MakeSlice(v.Type(), len(elem.Children), len(elem.Children))
			for i, child := range elem.Children {
				if err := unmarshalValue(child, slice.Index(i)); err != nil {
					return err
				}
			}
			v.Set(slice)
		}

	case reflect.Struct:
		// Nested struct - elem should be a sequence
		if elem.Tag.Number == TagSequence && len(elem.Children) > 0 {
			// Re-marshal children and unmarshal
			data := MarshalElement(elem)
			return UnmarshalStruct(data, v.Addr().Interface())
		}
		return errors.New("expected sequence for struct")

	default:
		return fmt.Errorf("unsupported type: %v", v.Kind())
	}

	return nil
}

// Convenience functions

// Marshal marshals a value to BER
func Marshal(v interface{}) ([]byte, error) {
	return MarshalStruct(v)
}

// Unmarshal unmarshals BER to a value
func Unmarshal(data []byte, v interface{}) error {
	return UnmarshalStruct(data, v)
}

// MustMarshal marshals or panics
func MustMarshal(v interface{}) []byte {
	data, err := Marshal(v)
	if err != nil {
		panic(err)
	}
	return data
}

// MustUnmarshal unmarshals or panics
func MustUnmarshal(data []byte, v interface{}) {
	if err := Unmarshal(data, v); err != nil {
		panic(err)
	}
}
