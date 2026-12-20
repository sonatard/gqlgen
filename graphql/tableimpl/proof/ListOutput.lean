namespace ListOutput

abbrev Path := List Nat

inductive Value where
  | null
  | scalar (v : Nat)
  | array (items : List Value)

structure Result where
  value : Value
  errors : List Path

-- The caller consumes a null according to the child's declared nullability.
-- A nil Go slice is distinct from a list that became null after marshaling.
inductive Shape where
  | leaf (resolve : Path → Result)
  | list (nullable elemRequired : Bool) (width : Path → Option Nat) (child : Shape)

def hasNull : List Value → Bool
  | [] => false
  | .null :: _ => true
  | _ :: rest => hasNull rest

def invalid (v : Value) : Bool :=
  match v with
  | .null => true
  | _ => false

theorem scan_eq (xs : List Value) : hasNull xs = xs.any invalid := by
  induction xs with
  | nil => rfl
  | cons x xs ih => cases x <;> simp [hasNull, invalid, ih]

def generated (required : Bool) (xs : List Value) : Value :=
  if required && hasNull xs then .null else .array xs

-- marshalList returns immediately for empty slices.
def table (required : Bool) (xs : List Value) : Value :=
  if xs.isEmpty then .array []
  else if required && xs.any invalid then .null else .array xs

-- Model completed children in index order. Errors are retained even if
-- the enclosing list collapses. Concurrent arrival order is unobservable.
def functionsRun : Shape → Path → Result
  | .leaf resolve, p => resolve p
  | .list nullable required width child, p =>
    let n := width p
    if nullable && n.isNone then ⟨.null, []⟩
    else
      let results := (List.range (n.getD 0)).map fun i => functionsRun child (p ++ [i])
      ⟨generated required (results.map Result.value), results.flatMap Result.errors⟩

def tableRun : Shape → Path → Result
  | .leaf resolve, p => resolve p
  | .list nullable required width child, p =>
    match width p with
    | none => ⟨if nullable then .null else .array [], []⟩
    | some 0 => ⟨.array [], []⟩
    | some (n + 1) =>
      let results := (List.range (n + 1)).map fun i => tableRun child (p ++ [i])
      ⟨table required (results.map Result.value), results.flatMap Result.errors⟩

theorem output_eq (s : Shape) (p : Path) :
    functionsRun s p = tableRun s p := by
  have h : generated = table := by
    funext required xs
    cases xs <;> simp [generated, table, scan_eq]
  induction s generalizing p with
  | leaf => rfl
  | list nullable required width child ih =>
    rw [functionsRun, tableRun]
    cases width p with
    | none => cases nullable <;> simp [generated, hasNull]
    | some n =>
      cases n with
      | zero => simp [generated, hasNull]
      | succ n => simp [ih, h]

#print axioms scan_eq
#print axioms output_eq
end ListOutput
