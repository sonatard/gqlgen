namespace ListOutput

abbrev Path := List Nat

inductive Value where
  | null
  | requiredNull
  | object (fields : List Value)
  | scalar (v : Nat)
  | array (items : List Value)

structure Result where
  value : Value
  errors : List Path

-- The caller consumes a null according to the child's declared nullability.
-- A nil Go slice is distinct from a list that became null after marshaling.
inductive Shape where
  | object (n : Nat) (required : Fin n → Bool) (children : Fin n → Shape)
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

-- Generated branches count invalid fields. The table tests each field's
-- non-null flag. Model the final count after all field jobs have finished.
abbrev Field := Bool × Result

def violations : List Field → Nat
  | [] => 0
  | (true, ⟨.null, _⟩) :: rest
  | (false, ⟨.requiredNull, _⟩) :: rest => violations rest + 1
  | _ :: rest => violations rest

def isInvalid (f : Field) : Bool :=
  if f.1 then invalid f.2.value
  else match f.2.value with
    | .requiredNull => true
    | _ => false

theorem invalid_eq (fs : List Field) :
    violations fs > 0 ↔ fs.any isInvalid = true := by
  induction fs with
  | nil => simp [violations]
  | cons f fs ih =>
    obtain ⟨b, v, errors⟩ := f
    cases b <;> cases v <;> simp [violations, isInvalid, invalid, ih]

def assemble (fs : List Field) (collapse : Bool) : Result :=
  ⟨if collapse then .null else .object (fs.map fun f => f.2.value),
    fs.flatMap fun f => f.2.errors⟩

theorem collapse_iff (fs : List Field) :
    (assemble fs (decide (violations fs > 0))).value = .null ↔
      ∃ f ∈ fs, isInvalid f = true := by
  rw [← List.any_eq_true, ← invalid_eq]
  by_cases h : violations fs > 0 <;> simp [assemble, h]

-- Object paths use collected field positions as abstract response keys.
-- Model completed children in index order. Errors are retained even if
-- the enclosing list collapses. Concurrent arrival order is unobservable.
def functionsRun : Shape → Path → Result
  | .object n required children, p =>
    let fs := List.ofFn fun i : Fin n => (required i, functionsRun (children i) (p ++ [i.val]))
    assemble fs (decide (violations fs > 0))
  | .leaf resolve, p => resolve p
  | .list nullable required width child, p =>
    let n := width p
    if nullable && n.isNone then ⟨.null, []⟩
    else
      let results := (List.range (n.getD 0)).map fun i => functionsRun child (p ++ [i])
      ⟨generated required (results.map Result.value), results.flatMap Result.errors⟩

def tableRun : Shape → Path → Result
  | .object n required children, p =>
    let fs := List.ofFn fun i : Fin n => (required i, tableRun (children i) (p ++ [i.val]))
    assemble fs (fs.any isInvalid)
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
  | object n required children ih =>
    rw [functionsRun, tableRun]
    have eq (fs : List Field) : decide (violations fs > 0) = fs.any isInvalid := by
      apply Bool.eq_iff_iff.mpr
      rw [decide_eq_true_iff, invalid_eq]
    simp only [eq, ih]
  | list nullable required width child ih =>
    rw [functionsRun, tableRun]
    cases width p with
    | none => cases nullable <;> simp [generated, hasNull]
    | some n =>
      cases n with
      | zero => simp [generated, hasNull]
      | succ n => simp [ih, h]

#print axioms collapse_iff
#print axioms invalid_eq
#print axioms scan_eq
#print axioms output_eq
end ListOutput
