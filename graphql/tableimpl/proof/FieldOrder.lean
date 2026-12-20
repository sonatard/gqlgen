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

section Linking
variable [DecidableEq Key]

-- Model the name switch and the map filled by Object.link. The payload
-- may be a complete resolver, including its argument and output handlers.
def lookup : List (Key × Value) → Key → Option Value
  | [], _ => none
  | (k, v) :: xs, name => if name = k then some v else lookup xs name

def register : List (Key × Value) → (Key → Option Value) → Key → Option Value
  | [], m => m
  | (k, v) :: xs, m => register xs (fun name => if name = k then some v else m name)

private theorem untouched (xs : List (Key × Value)) (m : Key → Option Value)
    (name : Key) (absent : name ∉ xs.map Prod.fst) :
    register xs m name = m name := by
  induction xs generalizing m with
  | nil => rfl
  | cons x xs ih =>
    obtain ⟨k,v⟩ := x
    simp at absent
    rw [register, ih]
    · simp [absent.1]
    · simpa using absent.2

private theorem bound (xs : List (Key × Value)) (m : Key → Option Value)
    (name : Key) (v : Value) (unique : (xs.map Prod.fst).Nodup)
    (hit : (name,v) ∈ xs) :
    lookup xs name = some v ∧ register xs m name = some v := by
  induction xs generalizing m with
  | nil => simp at hit
  | cons x xs ih =>
    obtain ⟨k,w⟩ := x
    obtain ⟨fresh, distinct⟩ := List.nodup_cons.mp unique
    rw [lookup, register]
    cases List.mem_cons.mp hit with
    | inl eq =>
      cases eq
      rw [untouched _ _ _ fresh]
      simp
    | inr mem =>
      have ne : name ≠ k := by
        intro eq
        apply fresh
        exact List.mem_map.mpr ⟨(name,v), mem, eq⟩
      rw [ite_eq_right ne]
      exact ih _ distinct mem

-- Each occurrence supplies its own arguments and child selections.
theorem linked_query_eq {Result : Type} (invoke : Fin n → Value → Result)
    (alias name : Fin n → Key) (cases entries : List (Key × Value))
    (same : cases.Perm entries) (unique : (cases.map Prod.fst).Nodup)
    (known : ∀ i, name i ∈ cases.map Prod.fst)
    (a b : List (Fin n)) (allA : ∀ i, i ∈ a) (allB : ∀ i, i ∈ b) :
    response alias (fun i => (lookup cases (name i)).map (invoke i)) a =
      response alias (fun i => (register entries (fun _ => none) (name i)).map (invoke i)) b := by
  apply query_eq _ _ _ _ _ allA allB
  intro i
  obtain ⟨⟨k,v⟩, h, eq⟩ := List.mem_map.mp (known i)
  change k = name i at eq
  subst k
  have u := (same.map Prod.fst).nodup_iff.mp unique
  apply congrArg (Option.map (invoke i))
  exact (bound _ (fun _ => none) _ _ unique h).1.trans
    (bound _ _ _ _ u (same.mem_iff.mp h)).2.symm

#print axioms linked_query_eq
end Linking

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
