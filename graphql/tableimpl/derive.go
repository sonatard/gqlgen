package tableimpl

import (
	"context"
	"fmt"
	"reflect"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/99designs/gqlgen/graphql"
)

// The tables leave the Out of a field, and the In of an argument or input field, to Link
// when the GraphQL type and the Go type of the values decide it: the generated code then
// gives the Go type as a nil pointer to it, (*V)(nil), instead of building the Out or In.
// Link builds what the generated code would have built for the type: the Out of the
// pointers to an object, of a type that marshals itself or of a list of those, and the
// In of an input object, of a type that unmarshals itself or of a list of those. The
// tables of a large schema have thousands of such type references, which then cost
// nothing to compile.

// typeKey identifies an Out or In that Link derives: the GraphQL type it is for and the
// Go type of its values. Link derives them for named types and lists of named types,
// which the key describes without formatting the GraphQL type, as the tables of a large
// schema look up thousands of them when the schema is created, and for the lists of lists
// whose keys hold the formatted type, including nullability at each level.
type typeKey struct {
	name                    string
	nonNull, list, elemNull bool
	goType                  reflect.Type
}

func keyOf(typ *ast.Type, t reflect.Type) typeKey {
	if typ.Elem == nil {
		return typeKey{name: typ.NamedType, nonNull: typ.NonNull, goType: t}
	}
	// Keep every list and element nullability marker in the cache key.
	if typ.Elem.Elem != nil {
		return typeKey{name: typ.String(), goType: t}
	}
	return typeKey{
		name:     typ.Elem.NamedType,
		nonNull:  typ.NonNull,
		list:     true,
		elemNull: !typ.Elem.NonNull,
		goType:   t,
	}
}

// goType returns the Go type that zero, a nil pointer to it, gives, and false when zero
// is not such a pointer.
func goType(zero any) (reflect.Type, bool) {
	t := reflect.TypeOf(zero)
	if t == nil || t.Kind() != reflect.Pointer {
		return nil, false
	}
	return t.Elem(), true
}

// notGoType is the message of the panic for zero, the type that of gives in the tables,
// when it is not a nil pointer to a Go type.
func notGoType(of string, zero any) string {
	return fmt.Sprintf("tableimpl:the type of %s is %T, not a nil pointer to a Go type", of, zero)
}

// derivedOut returns the Out of the values of t for a field of the GraphQL type typ.
func (s *Schema[EC]) derivedOut(typ *ast.Type, t reflect.Type) *Out[EC] {
	key := keyOf(typ, t)
	if o := s.outs[key]; o != nil {
		return o
	}
	o := s.newOut(typ, t)
	s.outs[key] = o
	return o
}

func (s *Schema[EC]) newOut(typ *ast.Type, t reflect.Type) *Out[EC] {
	name := typ.String()
	if typ.Elem != nil {
		// A type that marshals itself, such as a named slice type with the method, is
		// bound to the list as a whole, as the functions mode marshals it.
		if t.Implements(marshalerType) {
			if t.Kind() == reflect.Pointer {
				return selfPtrOut[EC](name, t)
			}
			return selfOut[EC](name, t)
		}
		if t.Kind() != reflect.Slice {
			panic("tableimpl:no Out to derive for " + t.String() + " as " + name)
		}
		if typ.Elem.Elem != nil {
			if codec := s.defaultOut(typ); codec != nil && reflect.TypeOf(codec.zero) == t {
				return codec
			}
		}
		return s.listOut(typ, t, s.derivedOut(typ.Elem, t.Elem()))
	}
	def := s.definition(typ.NamedType)
	switch def.Kind {
	case ast.Object:
		o := s.objects[def.Name]
		if o == nil {
			panic("tableimpl:the tables have no object " + def.Name)
		}
		if t.Kind() == reflect.Pointer {
			return objectPtrOut(name, o, t)
		}
		if t.Kind() == reflect.Struct && s.defaultTypes[def.Name] == reflect.PointerTo(t) {
			return &Out[EC]{
				accept: func(v any) bool { return reflect.TypeOf(v) == t },
				marshal: func(ctx context.Context, ec EC, sel ast.SelectionSet, v any) graphql.Marshaler {
					p := reflect.New(t)
					p.Elem().Set(reflect.ValueOf(v))
					return o.Marshal(ctx, ec, sel, p.Interface())
				},
				name: t.String(),
				zero: reflect.Zero(t).Interface(),
			}
		}
	case ast.Interface, ast.Union:
		if m := s.interfaces[def.Name]; m != nil {
			return interfaceOut(name, t, m)
		}
		if t.Kind() == reflect.Interface {
			return s.interfaceDispatchOut(name, def, t)
		}
	case ast.Scalar, ast.Enum:
		if t.Kind() == reflect.Pointer {
			return selfPtrOut[EC](name, t)
		}
		return selfOut[EC](name, t)
	}
	panic("tableimpl:no Out to derive for " + t.String() + " as " + name)
}

// interfaceOut returns the Out of an interface or union type marshaled by m without
// instantiating generics per interface type.
func interfaceOut[EC any](
	typ string,
	t reflect.Type,
	m func(ctx context.Context, ec EC, sel ast.SelectionSet, v any) graphql.Marshaler,
) *Out[EC] {
	nonNull := isNonNull(typ)
	return &Out[EC]{
		accept: func(v any) bool {
			if v == nil {
				return false
			}
			return reflect.TypeOf(v).Implements(t)
		},
		marshal: func(ctx context.Context, ec EC, sel ast.SelectionSet, v any) graphql.Marshaler {
			if v == nil {
				return null(ctx, nonNull, typ)
			}
			return m(ctx, ec, sel, v)
		},
		name: "<nil>",
		zero: nil,
	}
}

type implEntry[EC Context] struct {
	typ reflect.Type
	obj *Object[EC]
	ptr bool
}

// interfaceDispatchOut returns the Out of an interface or union type whose implementors
// are all standard object models registered in s.defaultTypes, dispatching directly to
// their Object tables without a generated type-switch function.
func (s *Schema[EC]) interfaceDispatchOut(
	typ string,
	def *ast.Definition,
	t reflect.Type,
) *Out[EC] {
	nonNull := isNonNull(typ)
	possible := s.schema.GetPossibleTypes(def)
	entries := make([]implEntry[EC], 0, len(possible)*2)
	for _, p := range possible {
		if p.Kind != ast.Object {
			continue
		}
		o := s.objects[p.Name]
		pt := s.defaultTypes[p.Name]
		if o == nil || pt == nil {
			panic("tableimpl:no default type for implementor " + p.Name + " of " + def.Name)
		}
		if pt.Implements(t) {
			entries = append(entries, implEntry[EC]{typ: pt, obj: o, ptr: true})
		}
		if pt.Kind() == reflect.Pointer && pt.Elem().Implements(t) {
			entries = append(entries, implEntry[EC]{typ: pt.Elem(), obj: o, ptr: false})
		}
	}
	var byType map[reflect.Type]implEntry[EC]
	if len(entries) > 8 {
		byType = make(map[reflect.Type]implEntry[EC], len(entries))
		for _, e := range entries {
			byType[e.typ] = e
		}
	}
	ifaceName := def.Name
	return &Out[EC]{
		accept: func(v any) bool {
			if v == nil {
				return false
			}
			return reflect.TypeOf(v).Implements(t)
		},
		marshal: func(ctx context.Context, ec EC, sel ast.SelectionSet, v any) graphql.Marshaler {
			if v == nil {
				return null(ctx, nonNull, typ)
			}
			rt := reflect.TypeOf(v)
			var entry implEntry[EC]
			var found bool
			if byType != nil {
				entry, found = byType[rt]
			} else {
				for i := range entries {
					if entries[i].typ == rt {
						entry, found = entries[i], true
						break
					}
				}
			}
			if found {
				if entry.ptr {
					if reflect.ValueOf(v).IsNil() {
						return graphql.Null
					}
					return entry.obj.Marshal(ctx, ec, sel, v)
				}
				ptr := reflect.New(rt)
				ptr.Elem().Set(reflect.ValueOf(v))
				return entry.obj.Marshal(ctx, ec, sel, ptr.Interface())
			}
			if m, ok := v.(graphql.Marshaler); ok {
				return m
			}
			panic(fmt.Errorf(
				"unexpected type %T; non-generated variants of %s must implement graphql.Marshaler",
				v, ifaceName,
			))
		},
		name: "<nil>",
		zero: nil,
	}
}

// defaultOut returns the Out of typ when it matches a registered default Out, a default
// built-in scalar, or a registered default Go type, including lists of these types.
func (s *Schema[EC]) defaultOut(typ *ast.Type) *Out[EC] {
	if len(s.defaultOuts) > 0 {
		if o := s.defaultOuts[typ.String()]; o != nil {
			return o
		}
	}
	if o := s.defaultBuiltinOut(typ); o != nil {
		return o
	}
	// Compose lists around explicitly registered codecs as well as nested lists.
	if s.ComposeLists && typ.Elem != nil &&
		(typ.Elem.Elem != nil || s.defaultOuts[typ.Elem.String()] != nil) {
		key := keyOf(typ, nil)
		if cached := s.outs[key]; cached != nil {
			return cached
		}
		elem := s.defaultOut(typ.Elem)
		if elem == nil {
			return nil
		}
		list := s.listOut(typ, reflect.SliceOf(reflect.TypeOf(elem.zero)), elem)
		s.outs[key] = list
		return list
	}
	if t := s.defaultGoType(typ); t != nil {
		return s.derivedOut(typ, t)
	}
	return nil
}

// defaultIn returns the In of typ when it matches a registered default In, a default
// built-in scalar, or a registered default Go type, including lists of these types.
func (s *Schema[EC]) defaultIn(typ *ast.Type) *In[EC] {
	if len(s.defaultIns) > 0 {
		if in := s.defaultIns[typ.String()]; in != nil {
			return in
		}
	}
	if in := s.defaultBuiltinIn(typ); in != nil {
		return in
	}
	// Compose lists around explicitly registered codecs as well as nested lists.
	if s.ComposeLists && typ.Elem != nil &&
		(typ.Elem.Elem != nil || s.defaultIns[typ.Elem.String()] != nil) {
		key := keyOf(typ, nil)
		if cached := s.ins[key]; cached != nil {
			return cached
		}
		elem := s.defaultIn(typ.Elem)
		if elem == nil {
			return nil
		}
		list := s.ListIn(typ, reflect.SliceOf(elem.goType), elem)
		s.ins[key] = list
		return list
	}
	if t := s.defaultGoType(typ); t != nil {
		return s.derivedIn(typ, t)
	}
	return nil
}

// defaultGoType returns the default Go reflect.Type for typ based on s.defaultTypes, or
// nil when typ is not covered by registered defaults.
func (s *Schema[EC]) defaultGoType(typ *ast.Type) reflect.Type {
	if typ.Elem != nil {
		if typ.Elem.Elem != nil {
			return nil
		}
		def := s.schema.Types[typ.Elem.NamedType]
		if def == nil {
			return nil
		}
		if def.Kind == ast.InputObject {
			t := s.defaultTypes[def.Name]
			if t == nil {
				return nil
			}
			return reflect.SliceOf(reflect.PointerTo(t))
		}
		elem := s.defaultGoType(typ.Elem)
		if elem == nil {
			return nil
		}
		return reflect.SliceOf(elem)
	}
	t := s.defaultTypes[typ.NamedType]
	if t == nil {
		return nil
	}
	def := s.schema.Types[typ.NamedType]
	if def == nil {
		return nil
	}
	switch def.Kind {
	case ast.Object, ast.Interface, ast.Union:
		return t
	case ast.InputObject, ast.Enum, ast.Scalar:
		if typ.NonNull {
			return t
		}
		return reflect.PointerTo(t)
	}
	return nil
}

// A derived interface or union list can contain both pointers and values.
// Only collect parents for implementations that actually have batch fields.
// ResolveBatch is present on the sparse overrides even before an object links.
type abstractBatchPlan struct {
	names  map[reflect.Type]string
	fields map[string]bool
}

func (s *Schema[EC]) abstractBatches(def *ast.Definition) *abstractBatchPlan {
	var plan *abstractBatchPlan
	for _, impl := range s.schema.GetPossibleTypes(def) {
		obj, t := s.objects[impl.Name], s.defaultTypes[impl.Name]
		if obj == nil || t == nil || t.Kind() != reflect.Pointer {
			continue
		}
		for i := range obj.fields {
			if obj.fields[i].ResolveBatch != nil {
				if plan == nil {
					plan = &abstractBatchPlan{
						names:  make(map[reflect.Type]string),
						fields: make(map[string]bool),
					}
				}
				plan.names[t] = impl.Name
				plan.names[t.Elem()] = impl.Name
				plan.fields[obj.fields[i].Name] = true
			}
		}
	}
	return plan
}

// Check only the current object level. Aliases preserve Field.Name. Named
// fragments may contain batch fields, so keep the normal grouping path for
// them without walking a potentially shared fragment graph.
func (p *abstractBatchPlan) needed(sel ast.SelectionSet) bool {
	for _, selection := range sel {
		switch f := selection.(type) {
		case *ast.Field:
			if p.fields[f.Name] {
				return true
			}
		case *ast.InlineFragment:
			if p.needed(f.SelectionSet) {
				return true
			}
		default:
			return true
		}
	}
	return false
}

func withAbstractBatchParents(
	ctx context.Context,
	list reflect.Value,
	names map[reflect.Type]string,
) context.Context {
	type group struct {
		parents reflect.Value
		indices map[int]int
	}
	groups := make(map[string]*group)
	for i := 0; i < list.Len(); i++ {
		v := list.Index(i).Elem()
		if !v.IsValid() {
			continue
		}
		name, ok := names[v.Type()]
		if !ok {
			continue
		}
		if v.Kind() != reflect.Pointer {
			p := reflect.New(v.Type())
			p.Elem().Set(v)
			v = p
		}
		g := groups[name]
		if g == nil {
			g = &group{parents: reflect.Zero(reflect.SliceOf(v.Type())), indices: make(map[int]int)}
			groups[name] = g
		}
		g.indices[i] = g.parents.Len()
		g.parents = reflect.Append(g.parents, v)
	}
	for name, g := range groups {
		ctx = graphql.WithBatchParents(ctx, name, g.parents.Interface(), g.indices)
	}
	return ctx
}

func withGrownStack(
	marshal func(ctx context.Context, i int) graphql.Marshaler,
) func(ctx context.Context, i int) graphql.Marshaler {
	return func(ctx context.Context, i int) graphql.Marshaler {
		growStack(0)
		return marshal(ctx, i)
	}
}

// listOut returns the Out of the slices of type t for the list type typ, whose elements
// are marshaled by their derived Out. It marshals as marshalList does, through reflect.
func (s *Schema[EC]) listOut(typ *ast.Type, t reflect.Type, elem *Out[EC]) *Out[EC] {
	def := s.definition(typ.Elem.Name())
	var batches *abstractBatchPlan
	abstract := typ.Elem.Elem == nil && t.Elem().Kind() == reflect.Interface &&
		(def.Kind == ast.Interface || def.Kind == ast.Union) && s.interfaces[def.Name] == nil
	directBatch := false
	if def.Kind == ast.Object && typ.Elem.Elem == nil && t.Elem().Kind() == reflect.Pointer {
		if obj := s.objects[def.Name]; obj != nil {
			for _, field := range obj.fields {
				if field.ResolveBatch != nil {
					directBatch = true
					break
				}
			}
		}
	}
	if abstract {
		batches = s.abstractBatches(def)
	}
	o := ListOptions{
		Nullable:    !typ.NonNull,
		ElemNonNull: typ.Elem.NonNull,
		// Only scalars count as leaves, as in the generator, not enums.
		Leaf:             def.Kind == ast.Scalar,
		WorkerLimit:      s.WorkerLimit,
		OmitPanicHandler: s.OmitPanicHandler,
	}
	return &Out[EC]{
		accept: func(v any) bool { return reflect.TypeOf(v) == t },
		marshal: func(ctx context.Context, ec EC, sel ast.SelectionSet, v any) graphql.Marshaler {
			// A value of another type, or a nil any, is a nil slice, as for ListOut.
			rv := reflect.ValueOf(v)
			if !rv.IsValid() || rv.Type() != t {
				rv = reflect.Zero(t)
			}
			if o.Nullable && rv.IsNil() {
				return graphql.Null
			}
			if directBatch {
				ctx = graphql.WithBatchParents(ctx, def.Name, v, nil)
			}
			if batches != nil && batches.needed(sel) {
				ctx = withAbstractBatchParents(ctx, rv, batches.names)
			}
			var ret graphql.Array
			if o.Leaf {
				ret = graphql.MarshalSliceInOrder(ctx, rv.Len(),
					func(ctx context.Context, i int) graphql.Marshaler {
						return elem.marshal(ctx, ec, sel, rv.Index(i).Interface())
					})
			} else {
				marshal := func(ctx context.Context, i int) graphql.Marshaler {
					e := rv.Index(i)
					fc := graphql.GetFieldContext(ctx)
					fc.Result = e.Addr().Interface()
					return elem.marshal(ctx, ec, sel, e.Interface())
				}
				// Abstract dispatch adds frames before the concrete object runs.
				// Grow new element goroutines early, as for concurrent root fields.
				// Only these lists pay for the wrapper.
				if abstract && rv.Len() > 1 {
					marshal = withGrownStack(marshal)
				}
				ret = graphql.MarshalSliceConcurrently(
					ctx, rv.Len(), o.WorkerLimit, o.OmitPanicHandler, marshal)
			}
			if o.ElemNonNull {
				return graphql.NullIfAnyNull(ret)
			}
			return ret
		},
		name: t.String(),
		zero: reflect.Zero(t).Interface(),
	}
}

// derivedIn returns the In of the values of t for an argument or input field of the
// GraphQL type typ.
func (s *Schema[EC]) derivedIn(typ *ast.Type, t reflect.Type) *In[EC] {
	key := keyOf(typ, t)
	if in := s.ins[key]; in != nil {
		return in
	}
	in := s.newIn(typ, t)
	s.ins[key] = in
	return in
}

func (s *Schema[EC]) newIn(typ *ast.Type, t reflect.Type) *In[EC] {
	name := typ.String()
	// A nullable reference unmarshals null as nil, if the Go type can be nil.
	nullable := !typ.NonNull
	if typ.Elem != nil {
		// A type that unmarshals itself is bound to the list as a whole, as for newOut.
		if t.Kind() == reflect.Pointer && t.Implements(unmarshalerType) {
			return gqlPtrIn[EC](nullable, t)
		}
		if reflect.PointerTo(t).Implements(unmarshalerType) {
			return gqlIn[EC](nullable, t)
		}
		if t.Kind() != reflect.Slice {
			panic("tableimpl:no In to derive for " + t.String() + " as " + name)
		}
		if typ.Elem.Elem != nil {
			if codec := s.defaultIn(typ); codec != nil && codec.goType == t {
				return codec
			}
		}
		return s.ListIn(typ, t, s.derivedIn(typ.Elem, t.Elem()))
	}
	def := s.definition(typ.NamedType)
	switch def.Kind {
	case ast.InputObject:
		in := s.inputs[def.Name]
		if in == nil {
			panic("tableimpl:the tables have no input " + def.Name)
		}
		// The inputs that unmarshal to a pointer or a map keep their unmarshaler.
		if in.Pointer || in.IsMap {
			break
		}
		x := inputIn[EC]{in: &In[EC]{}, input: in}
		if t == in.Type {
			x.link()
			return x.in
		}
		if t == reflect.PointerTo(in.Type) {
			x.pointer, x.nullable = true, nullable
			x.link()
			return x.in
		}
	case ast.Scalar, ast.Enum:
		base := t
		if t.Kind() == reflect.Pointer {
			base = t.Elem()
		}
		if reflect.PointerTo(base).Implements(reflect.TypeFor[graphql.ContextUnmarshaler]()) {
			zero := reflect.Zero(t).Interface()
			return &In[EC]{
				goType: t, zero: zero, nilable: nilable(t),
				accept: func(v any) bool { return reflect.TypeOf(v) == t },
				unmarshal: func(ctx context.Context, _ EC, v any) (any, error) {
					if nullable && v == nil && nilable(t) {
						return zero, nil
					}
					ptr := reflect.New(base)
					err := ptr.Interface().(graphql.ContextUnmarshaler).UnmarshalGQLContext(ctx, v)
					if t == base {
						ptr = ptr.Elem()
					}
					return ptr.Interface(), graphql.ErrorOnPath(ctx, err)
				},
			}
		}
		if t.Kind() == reflect.Pointer {
			return gqlPtrIn[EC](nullable, t)
		}
		return gqlIn[EC](nullable, t)
	}
	panic("tableimpl:no In to derive for " + t.String() + " as " + name)
}

// ListIn returns the In of the slices of type t for the list type typ, whose elements
// are unmarshaled by their derived In. It unmarshals as unmarshalList does, through
// reflect.
func (s *Schema[EC]) ListIn(typ *ast.Type, t reflect.Type, elem *In[EC]) *In[EC] {
	nullable := !typ.NonNull
	elemType := t.Elem()
	zero := reflect.Zero(t).Interface()
	return &In[EC]{
		unmarshal: func(ctx context.Context, ec EC, v any) (any, error) {
			if nullable && v == nil {
				return zero, nil
			}
			vSlice := graphql.CoerceList(v)
			res := reflect.MakeSlice(t, len(vSlice), len(vSlice))
			for i := range vSlice {
				ctx := graphql.WithPathContext(ctx, graphql.NewPathWithIndex(i))
				x, err := elem.unmarshal(ctx, ec, vSlice[i])
				if err != nil {
					return zero, err
				}
				// An element of another type leaves the zero value, as the assertion of
				// ListInOf does.
				if xv := reflect.ValueOf(x); xv.IsValid() && xv.Type() == elemType {
					res.Index(i).Set(xv)
				}
			}
			return res.Interface(), nil
		},
		accept:  func(v any) bool { return reflect.TypeOf(v) == t },
		zero:    zero,
		goType:  t,
		nilable: true,
	}
}

// InputDecoder resolves an input codec during schema construction.
func (s *Schema[EC]) InputDecoder(
	typ *ast.Type,
	t reflect.Type,
	in *In[EC],
) func(context.Context, EC, any) (any, error) {
	if in == nil {
		in = s.defaultIn(typ)
		if in == nil || in.goType != t {
			in = s.derivedIn(typ, t)
		}
	}
	return in.unmarshal
}
