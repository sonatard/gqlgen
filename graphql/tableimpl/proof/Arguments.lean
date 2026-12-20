import Std

namespace Arguments

-- none means absent. A present null is represented inside Value.
abbrev Fields (Key Value : Type) := Key → Option Value

variable {K V E : Type} [DecidableEq K]

def put (m : Fields K V) (k : K) (v : V) : Fields K V :=
  fun j => if j = k then some v else m j

-- A decoder can see only its own raw value. Argument directives that
-- inspect the whole map are excluded by the guard in parseFieldArgs.
variable (decode : K → Option V → Except E V)

def separate (raw : Fields K V) : List K → Fields K V → Except E (Fields K V)
  | [], out => .ok out
  | k :: ks, out =>
    match decode k (raw k) with
    | .error err => .error err
    | .ok v => separate raw ks (put out k v)

def reuse : List K → Fields K V → Except E (Fields K V)
  | [], m => .ok m
  | k :: ks, m =>
    match decode k (m k) with
    | .error err => .error err
    | .ok v => reuse ks (put m k v)

-- Pending keys still hold raw inputs. All other keys agree with the output.
private theorem loop (raw : Fields K V) (ks : List K) (m out : Fields K V)
    (unique : ks.Nodup)
    (pending : ∀ j ∈ ks, m j = raw j)
    (doneKeys : ∀ j ∉ ks, m j = out j) :
    reuse decode ks m = separate decode raw ks out := by
  induction ks generalizing m out with
  | nil =>
    have h : m = out := funext fun j => doneKeys j (by simp)
    simp [reuse, separate, h]
  | cons k ks ih =>
    obtain ⟨fresh, distinct⟩ := List.nodup_cons.mp unique
    rw [reuse, separate, pending k (by simp)]
    cases decode k (raw k) with
    | error => rfl
    | ok v =>
      apply ih _ _ distinct
      · intro j hj
        have ne : j ≠ k := fun eq => fresh (eq ▸ hj)
        simp [put, ne, pending j (by simp [hj])]
      · intro j hj
        by_cases eq : j = k
        · simp [put, eq]
        · simp [put, eq, doneKeys j (by simp [eq, hj])]

-- The map is fresh and unobserved outside the call. Both versions return
-- the same decoded map or the same first error, even after partial writes.
theorem parseFieldArgs (raw : Fields K V) (keys : List K)
    (unique : keys.Nodup) (domain : ∀ j, raw j ≠ none ↔ j ∈ keys) :
    reuse decode keys raw = separate decode raw keys (fun _ => none) := by
  apply loop decode raw keys _ _ unique
  · intro j _; rfl
  · intro j hj
    cases h : raw j with
    | none => rfl
    | some v => exact (hj ((domain j).mp (by simp [h]))).elim

#print axioms parseFieldArgs

end Arguments
