-- The linkStruct scan in graphql/tableimpl/reader.go. A slot is a Go field
-- index. The predicate includes both IsExported and strings.EqualFold.
namespace Readers

def scan (accepts : Nat → Bool) : List Nat → Option Nat → Option Nat
  | [], seen => seen
  | j :: rest, seen =>
    if accepts j then
      match seen with
      | some _ => none
      | none => scan accepts rest (some j)
    else scan accepts rest seen

-- A successful scan finds exactly one match, counting the slot already seen.
theorem scan_spec (accepts : Nat → Bool) (slots : List Nat) (seen : Option Nat)
    (target : Nat) :
    scan accepts slots seen = some target ↔
      seen.toList ++ slots.filter accepts = [target] := by
  induction slots generalizing seen with
  | nil => cases seen <;> simp [scan]
  | cons j rest ih =>
    cases h : accepts j <;> cases seen <;> simp [scan, h, ih]

variable {Field Value : Type}

-- Index the linked readers by schema position. Schema order and Go order
-- are independent. This model covers only fields that read a struct slot.
def link (schema : List Field) (width : Nat) (accepts : Field → Nat → Bool) :=
  schema.map fun f => scan (accepts f) (List.range width) none

theorem read_eq (schema : List Field) (width : Nat) (accepts : Field → Nat → Bool)
    (direct : Field → Nat) (obj : Nat → Value) (i slot : Nat) (f : Field)
    (field : schema[i]? = some f)
    (binding : direct f < width ∧ accepts f (direct f))
    (linked : (link schema width accepts)[i]? = some (some slot)) :
    obj slot = obj (direct f) := by
  simp [link, field] at linked
  have unique := (scan_spec _ _ _ _).mp linked
  have hit : direct f ∈ (List.range width).filter (accepts f) :=
    List.mem_filter.mpr ⟨List.mem_range.mpr binding.1, binding.2⟩
  simp at unique
  rw [unique] at hit
  simp at hit
  rw [hit]

#print axioms scan_spec
#print axioms read_eq

end Readers
