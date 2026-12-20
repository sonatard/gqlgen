import Std

namespace FieldOrder

-- Both modes call CollectFields. Each slot represents one collected field,
-- including its alias, arguments and merged selections.
variable {n : Nat} {Key Value State : Type}

-- For compatible selections, keep the first included occurrence of each
-- response key. Fragment expansion and merging child sets are shared Go code.
structure Choice (Key : Type) where
  key : Key
  skip : Bool
  included : Bool

section Selection
variable [DecidableEq Key]

def collect (seen : List Key) : List (Choice Key) → List Key
  | [] => []
  | x :: xs =>
    if x.skip || !x.included || decide (x.key ∈ seen) then collect seen xs
    else x.key :: collect (x.key :: seen) xs

theorem selected (k : Key) (seen : List Key) (xs : List (Choice Key)) :
    k ∈ collect seen xs ↔ k ∉ seen ∧
      ∃ x ∈ xs, x.key = k ∧ x.skip = false ∧ x.included = true := by
  induction xs generalizing seen with
  | nil => simp [collect]
  | cons x xs ih =>
    rw [collect]
    split <;> simp [ih] <;> grind

theorem once (seen : List Key) (xs : List (Choice Key)) :
    (collect seen xs).Nodup := by
  induction xs generalizing seen with
  | nil => simp [collect]
  | cons x xs ih =>
    rw [collect]
    split
    · exact ih _
    · exact List.nodup_cons.mpr ⟨by simp [selected], ih _⟩

end Selection

abbrev Slots (n : Nat) (Value : Type) := Fin n → Option Value

-- Completed jobs write to their original slots, never their finish positions.
def dispatch (resolve : Fin n → Value) : List (Fin n) → Slots n Value → Slots n Value
  | [], slots => slots
  | i :: rest, slots =>
    dispatch resolve rest (fun j => if j = i then some (resolve i) else slots j)

theorem slot_result (resolve : Fin n → Value) (jobs : List (Fin n))
    (slots : Slots n Value) (j : Fin n) :
    dispatch resolve jobs slots j =
      if j ∈ jobs then some (resolve j) else slots j := by
  induction jobs generalizing slots with
  | nil => simp [dispatch]
  | cons i rest ih =>
    rw [dispatch, ih]
    by_cases h : j = i <;> by_cases m : j ∈ rest <;> simp [h, m]

def response (alias : Fin n → Key) (resolve : Fin n → Value) (jobs : List (Fin n)) :=
  List.ofFn fun i => (alias i, dispatch resolve jobs (fun _ => none) i)

-- A generated switch and a linked table need only agree on selected slots.
-- No relation between their completion orders is required.
theorem query_eq (alias : Fin n → Key) (fn tbl : Fin n → Value)
    (a b : List (Fin n)) (allA : ∀ i, i ∈ a) (allB : ∀ i, i ∈ b)
    (binding : ∀ i, fn i = tbl i) :
    response alias fn a = response alias tbl b := by
  simp [response, slot_result, allA, allB, binding]

-- A mutation can observe all earlier writes. State may include the trace
-- of middleware entry and exit. The two loops accumulate outputs differently.
abbrev Step (Key State Value : Type) := Key → State → Value × State

def serial (step : Step Key State Value) : List Key → State → List Value × State
  | [], s => ([], s)
  | k :: ks, s =>
    let (v, next) := step k s
    let (vs, final) := serial step ks next
    (v :: vs, final)

def accumulate (step : Step Key State Value) :
    List Key → State → List Value → List Value × State
  | [], s, acc => (acc.reverse, s)
  | k :: ks, s, acc =>
    let (v, next) := step k s
    accumulate step ks next (v :: acc)

theorem mutation_eq (fn tbl : Step Key State Value) (ks : List Key) (s : State)
    (binding : ∀ k ∈ ks, ∀ st, fn k st = tbl k st) :
    accumulate tbl ks s [] = serial fn ks s := by
  suffices h : ∀ acc : List Value, accumulate tbl ks s acc =
      (acc.reverse ++ (serial fn ks s).1, (serial fn ks s).2) by
    simpa using h []
  induction ks generalizing s with
  | nil => simp [accumulate, serial]
  | cons k ks ih =>
    intro acc
    have rest : ∀ j ∈ ks, ∀ st, fn j st = tbl j st :=
      fun j hj => binding j (by simp [hj])
    simp [accumulate, serial, binding k (by simp), ih _ rest]

#print axioms selected
#print axioms once
#print axioms slot_result
#print axioms query_eq
#print axioms mutation_eq
end FieldOrder
