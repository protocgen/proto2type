package generator

import (
	"fmt"
	"strings"

	"google.golang.org/genproto/googleapis/api/annotations"
	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// FieldKind classifies a proto field into a language-agnostic category.
// Backends use this to select the correct type mapping and serialisation logic.
type FieldKind int

const (
	// FieldKindScalar is a primitive type (bool, int32, string, bytes, etc.).
	FieldKindScalar FieldKind = iota
	// FieldKindEnum is a protobuf enum.
	FieldKindEnum
	// FieldKindMessage is a user-defined message (not a WKT).
	FieldKindMessage
	// FieldKindTimestamp is google.protobuf.Timestamp.
	FieldKindTimestamp
	// FieldKindDuration is google.protobuf.Duration.
	FieldKindDuration
	// FieldKindWrapperBool is google.protobuf.BoolValue.
	FieldKindWrapperBool
	// FieldKindWrapperInt32 is google.protobuf.Int32Value.
	FieldKindWrapperInt32
	// FieldKindWrapperInt64 is google.protobuf.Int64Value.
	FieldKindWrapperInt64
	// FieldKindWrapperUInt32 is google.protobuf.UInt32Value.
	FieldKindWrapperUInt32
	// FieldKindWrapperUInt64 is google.protobuf.UInt64Value.
	FieldKindWrapperUInt64
	// FieldKindWrapperFloat is google.protobuf.FloatValue.
	FieldKindWrapperFloat
	// FieldKindWrapperDouble is google.protobuf.DoubleValue.
	FieldKindWrapperDouble
	// FieldKindWrapperString is google.protobuf.StringValue.
	FieldKindWrapperString
	// FieldKindWrapperBytes is google.protobuf.BytesValue.
	FieldKindWrapperBytes
	// FieldKindStruct is google.protobuf.Struct.
	FieldKindStruct
	// FieldKindValue is google.protobuf.Value.
	FieldKindValue
	// FieldKindListValue is google.protobuf.ListValue.
	FieldKindListValue
	// FieldKindFieldMask is google.protobuf.FieldMask.
	FieldKindFieldMask
	// FieldKindEmpty is google.protobuf.Empty.
	FieldKindEmpty
	// FieldKindAny is google.protobuf.Any.
	FieldKindAny
)

// String returns the human-readable name of a FieldKind.
func (k FieldKind) String() string {
	switch k {
	case FieldKindScalar:
		return "Scalar"
	case FieldKindEnum:
		return "Enum"
	case FieldKindMessage:
		return "Message"
	case FieldKindTimestamp:
		return "Timestamp"
	case FieldKindDuration:
		return "Duration"
	case FieldKindWrapperBool:
		return "WrapperBool"
	case FieldKindWrapperInt32:
		return "WrapperInt32"
	case FieldKindWrapperInt64:
		return "WrapperInt64"
	case FieldKindWrapperUInt32:
		return "WrapperUInt32"
	case FieldKindWrapperUInt64:
		return "WrapperUInt64"
	case FieldKindWrapperFloat:
		return "WrapperFloat"
	case FieldKindWrapperDouble:
		return "WrapperDouble"
	case FieldKindWrapperString:
		return "WrapperString"
	case FieldKindWrapperBytes:
		return "WrapperBytes"
	case FieldKindStruct:
		return "Struct"
	case FieldKindValue:
		return "Value"
	case FieldKindListValue:
		return "ListValue"
	case FieldKindFieldMask:
		return "FieldMask"
	case FieldKindEmpty:
		return "Empty"
	case FieldKindAny:
		return "Any"
	default:
		return "Unknown"
	}
}

// IsWrapper returns true if the kind is one of the google.protobuf wrapper types.
func (k FieldKind) IsWrapper() bool {
	switch k {
	case FieldKindWrapperBool, FieldKindWrapperInt32, FieldKindWrapperInt64,
		FieldKindWrapperUInt32, FieldKindWrapperUInt64,
		FieldKindWrapperFloat, FieldKindWrapperDouble,
		FieldKindWrapperString, FieldKindWrapperBytes:
		return true
	}
	return false
}

// ---------------------------------------------------------------------------
// IR types
// ---------------------------------------------------------------------------

// DomainFile is the top-level IR node for a single .proto source file.
type DomainFile struct {
	// SourcePath is the proto file path (e.g. "user.proto").
	SourcePath string
	// Package is the proto package name (e.g. "test.v1").
	Package string
	// Enums are the top-level enum definitions.
	Enums []*DomainEnum
	// Messages are the top-level message definitions.
	Messages []*DomainMessage
	// Services are the proto service definitions.
	Services []*DomainService
}

// DomainService is the IR for a single proto service.
type DomainService struct {
	// Name is the PascalCase service name (e.g. "UserService").
	Name string
	// FullName is the fully-qualified proto name (e.g. "test.v1.UserService").
	FullName string
	// Comment is the leading proto comment, if any.
	Comment string
	// Skip is true when the service has (proto2type.service).skip = true.
	Skip bool
	// Methods in declaration order.
	Methods []*DomainMethod
}

// DomainMethod is the IR for a single RPC method.
type DomainMethod struct {
	// Name is the PascalCase method name (e.g. "GetUser").
	Name string
	// Comment is the leading proto comment, if any.
	Comment string
	// InputType is the domain type name for the request (e.g. "GetUserRequest").
	InputType string
	// InputSourcePath is the proto file path of the request message when cross-file.
	InputSourcePath string
	// OutputType is the domain type name for the response (e.g. "GetUserResponse").
	OutputType string
	// OutputSourcePath is the proto file path of the response message when cross-file.
	OutputSourcePath string
	// ClientStreaming is true for client-streaming RPCs.
	ClientStreaming bool
	// ServerStreaming is true for server-streaming RPCs.
	ServerStreaming bool
	// Skip is true when the method has (proto2type.method).skip = true.
	Skip bool
}

// DomainMessage is the IR for a single proto message.
type DomainMessage struct {
	// Name is the PascalCase type name (e.g. "ModelCatalogEntry").
	// For nested messages this is flattened: Parent_Child.
	Name string
	// FullName is the fully-qualified proto name (e.g. "test.v1.User").
	FullName string
	// Comment is the leading proto comment, if any.
	Comment string
	// Fields in declaration order (excludes skipped fields and oneof members).
	Fields []*DomainField
	// Oneofs in declaration order.
	Oneofs []*DomainOneof
	// Enums defined inside this message.
	NestedEnums []*DomainEnum
	// Messages defined inside this message (excluding map-entry synthetics).
	NestedMessages []*DomainMessage
	// Skip is true when the message has (proto2type.message).skip = true.
	Skip bool
	// HasDocID is true when at least one field has (proto2type.field).document_id = true.
	HasDocID bool
	// ProtoGoIdent is the protogen.GoIdent for the proto message type.
	// Used by Go converters to emit qualified proto types (e.g. pb.User).
	ProtoGoIdent protogen.GoIdent
	// HasNonSyntheticOneof is true if the message has real (non-synthetic) oneofs.
	HasNonSyntheticOneof bool
	// HasEncryptedFields is true when at least one field has (proto2type.field).encrypt = true.
	HasEncryptedFields bool
	// HasComputedFields is true when at least one field has (proto2type.field).computed set.
	HasComputedFields bool
	// ProtoMsg is the underlying protogen.Message descriptor.
	ProtoMsg *protogen.Message
	// PostgresTableName is the resolved physical PostgreSQL table name for this message.
	PostgresTableName string
	// ValidateCELMessages holds non-empty message strings from (buf.validate.message).cel rules.
	ValidateCELMessages []string
}

// DomainField is the IR for a single message field.
type DomainField struct {
	// Name is the original proto field name (snake_case).
	Name string
	// PascalName is the PascalCase version of Name (e.g. "DisplayName").
	PascalName string
	// CamelName is the lowerCamelCase version of Name (e.g. "displayName").
	CamelName string
	// ProtoNumber is the proto field number, used for stable ordering.
	ProtoNumber int

	// Kind classifies the field (scalar, message, timestamp, enum, etc.).
	Kind FieldKind
	// ScalarKind is the proto scalar kind (only meaningful when Kind == FieldKindScalar).
	ScalarKind protoreflect.Kind

	// MessageTypeName is the PascalCase IR type name for message-typed fields.
	// Empty for scalars and WKTs.
	MessageTypeName string
	// MessageFullName is the fully qualified proto message name (e.g. "google.type.Date").
	MessageFullName string
	// MessageSourcePath is the proto file path of the referenced message type.
	// Empty when the message is in the same file.
	MessageSourcePath string
	// NeedsBox is true when a message-typed field requires heap allocation
	// (Box<T> in Rust) because the type is part of a recursive cycle.
	// False for non-recursive message fields (which can use Option<T> directly).
	NeedsBox bool
	// EnumTypeName is the PascalCase IR enum type name for enum-typed fields.
	// Empty for non-enum fields.
	EnumTypeName string
	// EnumFullName is the fully qualified proto enum name.
	EnumFullName string
	// EnumSourcePath is the proto file path of the referenced enum type.
	// Empty when the enum is in the same file.
	EnumSourcePath string
	// EnumDefaultName is the proto name of the first (zero-value) enum value.
	// Used by backends with explicit defaults (Kotlin, Python) when EnumAsString is true.
	EnumDefaultName string
	// EnumValueNames maps proto enum numbers to their proto value names.
	EnumValueNames map[int32]string

	// Optional is true for proto3 `optional` scalar fields.
	Optional bool
	// Repeated is true for `repeated` fields (but NOT maps).
	Repeated bool
	// IsMap is true for `map<K,V>` fields.
	IsMap bool

	// MapKey describes the key kind and scalar type (only set when IsMap is true).
	MapKey *MapTypeInfo
	// MapValue describes the value kind and type info (only set when IsMap is true).
	MapValue *MapTypeInfo

	// --- proto2type annotations ---

	// DocID is true when (proto2type.field).document_id = true.
	DocID bool
	// ServerTimestamp is true when (proto2type.field).server_timestamp = true.
	ServerTimestamp bool
	// FieldSkip is true when (proto2type.field).skip = true (this field was already
	// excluded from Fields, but we keep the flag for edge-case introspection).
	FieldSkip bool
	// NameOverride is the (proto2type.field).name value, or empty.
	NameOverride string
	// Inline is true when (proto2type.field).inline = true.
	Inline bool
	// EnumAsString is true when the enum should be serialised as its string name.
	EnumAsString bool
	// Omitempty is the resolved omitempty flag for this field.
	Omitempty bool
	// Deprecated is true when the field has the deprecated option set.
	Deprecated bool
	// Encrypt is true when (proto2type.field).encrypt = true.
	// Only valid for string fields. Generates EncryptFields/DecryptFields on storage types.
	Encrypt bool
	// Computed holds the computed/derived field config when (proto2type.field).computed is set.
	// nil means not a computed field. Computed fields are excluded from domain types
	// and auto-populated in FromDomain() from the source field via the transform.
	Computed *ComputedFieldIR
	// Proto2DefaultValue is the string representation of a proto2 custom default.
	// Empty for proto3 fields (which always use zero-value defaults).
	// TODO: Wire into TS/Go/Rust backends when proto2 support is needed.
	// Currently populated from descriptor but not consumed by any backend.
	Proto2DefaultValue string

	// FieldBehaviors from google.api.field_behavior annotations.
	// nil means no annotation present.
	FieldBehaviors []annotations.FieldBehavior

	// ValidateConstraints from buf/validate field annotations.
	// nil means no constraints annotated.
	ValidateConstraints *ValidateConstraints

	// Comment is the leading proto comment for this field, cleaned.
	Comment string

	// OneofName is the oneof group name when this field is a oneof variant.
	// Empty for non-oneof fields. (In the main Fields slice, oneof members
	// are NOT present; they appear only in DomainOneof.Variants.)
	OneofName string

	// IsOneof is true when this field represents a collapsed oneof group
	// in the Fields slice (inserted at the proto declaration position).
	IsOneof bool
	// OneofTypeName is the IR type name of the oneof enum (e.g. "UserContactMethod").
	// Only set when IsOneof is true.
	OneofTypeName string

	// --- Proto Go identifiers (used only by Go backend converters) ---

	// ProtoGoName is the Go field name in the generated proto struct (field.GoName).
	// May differ from PascalName (e.g. proto generates "Id" for "id").
	ProtoGoName string
	// ProtoEnumGoIdent is the protogen.GoIdent for enum types.
	// Used for QualifiedGoIdent to resolve e.g. pb.UserStatus.
	ProtoEnumGoIdent protogen.GoIdent
	// ProtoMessageGoIdent is the protogen.GoIdent for message types.
	// Used for QualifiedGoIdent to resolve e.g. pb.Tag.
	ProtoMessageGoIdent protogen.GoIdent
	// ProtoField is the underlying protogen.Field descriptor.
	ProtoField *protogen.Field
}

// ComputedFieldIR holds the configuration for a computed/derived field.
type ComputedFieldIR struct {
	// Source is the snake_case name of the source field.
	Source string
	// SourcePascal is the PascalCase name of the source field (for Go codegen).
	SourcePascal string
	// Transform is the transform to apply ("lower", "upper").
	Transform string
}

// MapTypeInfo captures the kind and type name of a map key or value.
type MapTypeInfo struct {
	Kind            FieldKind
	ScalarKind      protoreflect.Kind
	MessageTypeName string
	MessageFullName string
	EnumTypeName    string
	EnumFullName    string // Fully qualified proto enum name, for WKT detection (e.g. "google.protobuf.NullValue").
	SourcePath      string // ADD THIS: proto file path for cross-file import resolution

	// ProtoGoIdent is the protogen.GoIdent for the map value message type.
	// Used by Go backend converters for QualifiedGoIdent (e.g. pb.Settings).
	ProtoGoIdent protogen.GoIdent
}

// DomainEnum is the IR for a proto enum.
type DomainEnum struct {
	// Name is the PascalCase type name. For nested enums this is prefixed
	// with the parent message name (e.g. "UserSettings_Theme").
	Name string
	// FullName is the fully-qualified proto name (e.g. "test.v1.UserStatus").
	FullName string
	// Comment is the leading proto comment.
	Comment string
	// Values in declaration order.
	Values []*DomainEnumValue
}

// DomainEnumValue is a single enum value.
type DomainEnumValue struct {
	// Name is the PascalCase, prefix-stripped name (e.g. "Active").
	Name string
	// ProtoName is the original UPPER_SNAKE proto name (e.g. "USER_STATUS_ACTIVE").
	ProtoName string
	// Number is the proto enum numeric value.
	Number int32
	// IsDefault is true when Number == 0 and this is the first value.
	IsDefault bool
	// Comment is the leading proto comment.
	Comment string
}

// DomainOneof is the IR for a proto oneof group.
type DomainOneof struct {
	// Name is MessageName + PascalCase(oneof_name), e.g. "UserContactMethod".
	Name string
	// FieldName is the snake_case oneof field name (e.g. "contact_method").
	FieldName string
	// Variants in declaration order.
	Variants []*OneofVariant
	// ProtoGoName is the Go field name for this oneof in the generated proto struct.
	// e.g. "ContactMethod" — used in ToProto as out.ContactMethod = ...
	ProtoGoName string
	// Required is true when (buf.validate.oneof).required = true.
	Required bool
	// Comment is the leading proto comment for this oneof group, if any.
	Comment string
}

// OneofVariant is a single variant inside a oneof group.
type OneofVariant struct {
	// Name is the PascalCase variant name (e.g. "ContactEmail").
	Name string
	// ProtoName is the original proto field name (e.g. "contact_email").
	ProtoName string
	// Kind classifies the variant (scalar, message, timestamp, enum, etc.).
	Kind FieldKind
	// ScalarKind is set when Kind == FieldKindScalar.
	ScalarKind protoreflect.Kind
	// TypeName is the resolved type name for message/enum variants.
	TypeName string
	// MessageFullName is the fully qualified proto message name for message variants.
	MessageFullName string
	// SourcePath is the proto file path of the referenced type. Empty when same file.
	SourcePath string
	// EnumAsString is true when the enum should be serialised as its string name.
	EnumAsString bool
	// EnumFullName is the fully qualified proto enum name, for WKT detection (e.g. "google.protobuf.NullValue").
	EnumFullName string
	// EnumValueNames maps proto enum numbers to their proto value names.
	EnumValueNames map[int32]string
	// NeedsBox is true when a message-typed variant requires heap allocation
	// because the type is part of a recursive cycle.
	NeedsBox bool
	// ProtoGoIdent is the protogen.GoIdent for the oneof wrapper struct.
	// e.g. GoIdent for User_ContactEmail — used in ToProto/FromProto.
	ProtoGoIdent protogen.GoIdent
	// ProtoGoName is the Go field name in the proto wrapper struct.
	// e.g. "ContactEmail" — used to access the value inside the wrapper.
	ProtoGoName string
	// ProtoEnumGoIdent is the protogen.GoIdent for enum types.
	// Used for QualifiedGoIdent to resolve e.g. pb.Priority.
	ProtoEnumGoIdent protogen.GoIdent
	// ProtoMessageGoIdent is the protogen.GoIdent for message types.
	// Used for QualifiedGoIdent to resolve e.g. pb.Settings.
	ProtoMessageGoIdent protogen.GoIdent
	// ValidateConstraints holds buf/validate rules for this variant field.
	ValidateConstraints *ValidateConstraints
	// Comment is the leading proto comment for this variant field, cleaned.
	Comment string
	// NameOverride is the (proto2type.field).name value on this variant field, or empty.
	NameOverride string
	// ColumnMeta holds column-level metadata extracted from (proto2type.field).column
	// or legacy extension 50200 on this variant field.
	ColumnMeta *DorisColumnMetaIR
	// ProtoField is the underlying protogen.Field descriptor for this variant.
	ProtoField *protogen.Field
}

// ValidateConstraints holds buf/validate rules extracted from proto field options.
type ValidateConstraints struct {
	Required  bool
	MinLength *uint64
	MaxLength *uint64
	Pattern   string
	Email     bool
	UUID      bool
	URI       bool
	Gt        *string
	Gte       *string
	Lt        *string
	Lte       *string
	MinItems  *uint64
	MaxItems  *uint64

	// String constraints
	Len      *uint64 // exact string length
	Prefix   string  // string must start with
	Suffix   string  // string must end with
	Contains string  // string must contain
	Hostname bool    // string must be valid hostname
	IP       bool    // string must be valid IP

	// Numeric constraints
	Const *string  // field must equal this value
	In    []string // field must be one of these values
	NotIn []string // field must NOT be one of these values

	// Repeated constraints
	Unique bool                 // repeated items must be unique
	Items  *ValidateConstraints // repeated item-level constraints

	// Enum constraints
	DefinedOnly bool // enum value must be defined (not unknown)

	// CEL rules
	CELMessages []string // non-empty message strings from (buf.validate.field).cel

	// Meta
	IgnoreEmpty bool // skip validation when field is zero-value
}

// HasConstraints reports whether c is non-nil and has at least one validation rule set.
func (c *ValidateConstraints) HasConstraints() bool {
	if c == nil {
		return false
	}
	return c.Required ||
		c.MinLength != nil || c.MaxLength != nil ||
		c.Pattern != "" || c.Email || c.UUID || c.URI ||
		c.Gt != nil || c.Gte != nil || c.Lt != nil || c.Lte != nil ||
		c.MinItems != nil || c.MaxItems != nil ||
		c.Len != nil || c.Prefix != "" || c.Suffix != "" || c.Contains != "" ||
		c.Hostname || c.IP || c.Const != nil || len(c.In) > 0 || len(c.NotIn) > 0 ||
		c.Unique || (c.Items != nil && c.Items.HasConstraints()) ||
		c.DefinedOnly || len(c.CELMessages) > 0 || c.IgnoreEmpty
}

// ToPydanticArgs converts c into a slice of Pydantic Field(...) keyword argument strings.
func (c *ValidateConstraints) ToPydanticArgs() []string {
	if c == nil {
		return nil
	}
	// IgnoreEmpty: skip Field-level constraints — these will be enforced
	// by a @field_validator that checks only when the value is non-zero.
	if c.IgnoreEmpty {
		return nil
	}
	var args []string
	if c.MinLength != nil {
		args = append(args, fmt.Sprintf("min_length=%d", *c.MinLength))
	}
	if c.MaxLength != nil {
		args = append(args, fmt.Sprintf("max_length=%d", *c.MaxLength))
	}
	if c.Pattern != "" {
		escaped := strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(c.Pattern)
		args = append(args, fmt.Sprintf("pattern='%s'", escaped))
	} else if c.Email {
		args = append(args, `pattern='^[^@]+@[^@]+\\.[^@]+$'`)
	} else if c.UUID {
		args = append(args, "pattern='^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$'")
	} else if c.URI {
		args = append(args, "pattern='^[a-zA-Z][a-zA-Z0-9+.-]*://'")
	}
	if c.Gt != nil {
		args = append(args, fmt.Sprintf("gt=%s", *c.Gt))
	}
	if c.Gte != nil {
		args = append(args, fmt.Sprintf("ge=%s", *c.Gte))
	}
	if c.Lt != nil {
		args = append(args, fmt.Sprintf("lt=%s", *c.Lt))
	}
	if c.Lte != nil {
		args = append(args, fmt.Sprintf("le=%s", *c.Lte))
	}
	if c.MinItems != nil {
		args = append(args, fmt.Sprintf("min_length=%d", *c.MinItems))
	}
	if c.MaxItems != nil {
		args = append(args, fmt.Sprintf("max_length=%d", *c.MaxItems))
	}
	return args
}

// IsRequired reports whether f has google.api.field_behavior = REQUIRED.
func (f *DomainField) IsRequired() bool {
	for _, b := range f.FieldBehaviors {
		if b == annotations.FieldBehavior_REQUIRED {
			return true
		}
	}
	return false
}

// IsOutputOnly reports whether f has google.api.field_behavior = OUTPUT_ONLY.
func (f *DomainField) IsOutputOnly() bool {
	for _, b := range f.FieldBehaviors {
		if b == annotations.FieldBehavior_OUTPUT_ONLY {
			return true
		}
	}
	return false
}

// IsInputOnly reports whether f has google.api.field_behavior = INPUT_ONLY.
func (f *DomainField) IsInputOnly() bool {
	for _, b := range f.FieldBehaviors {
		if b == annotations.FieldBehavior_INPUT_ONLY {
			return true
		}
	}
	return false
}

// IsImmutable reports whether f has google.api.field_behavior = IMMUTABLE.
func (f *DomainField) IsImmutable() bool {
	for _, b := range f.FieldBehaviors {
		if b == annotations.FieldBehavior_IMMUTABLE {
			return true
		}
	}
	return false
}
