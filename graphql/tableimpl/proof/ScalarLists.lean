namespace ScalarLists

-- Model a list after the shared nil check and CoerceList. Path holds the
-- caller's context extended with the field name and element index.
variable {Raw Value Error Path : Type}
variable (decode : Raw → Except Error Value) (path : Nat → Path)

-- Functions mode supplies the index context to each element unmarshaler.
def atPath (p : Path) (x : Raw) : Except (Path × Error) Value :=
  match decode x with
  | .ok v => .ok v
  | .error e => .error (p, e)

def eager : List Raw → Nat → Except (Path × Error) (List Value)
  | [], _ => .ok []
  | x :: xs, i =>
    match atPath decode (path i) x with
    | .error e => .error e
    | .ok v => (eager xs (i + 1)).map (v :: ·)

-- The table setter constructs a path only on failure. The reversed prefix
-- represents the slots filled so far in the Go result slice.
def delayed : List Raw → Nat → List Value → Except (Path × Error) (List Value)
  | [], _, acc => .ok acc.reverse
  | x :: xs, i, acc =>
    match decode x with
    | .error e => .error (path i, e)
    | .ok v => delayed xs (i + 1) (v :: acc)

private theorem prefix_eq (xs : List Raw) (i : Nat) (acc : List Value) :
    delayed decode path xs i acc =
      (eager decode path xs i).map (acc.reverse ++ ·) := by
  induction xs generalizing i acc with
  | nil => simp [eager, delayed, Except.map]
  | cons x xs ih =>
    cases h : decode x with
    | error => simp [delayed, eager, atPath, h, Except.map]
    | ok v =>
      simp only [delayed, eager, atPath, h, ih]
      cases eager decode path xs (i + 1) <;> simp [Except.map]

theorem decode_eq (xs : List Raw) :
    delayed decode path xs 0 [] = eager decode path xs 0 := by
  rw [prefix_eq]
  cases eager decode path xs 0 <;> simp [Except.map]

#print axioms decode_eq
end ScalarLists
