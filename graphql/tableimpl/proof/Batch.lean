namespace Batch

-- One parent group, keyed by response alias. A value can be the entire
-- vector of results and per-item errors. The schedule lists requests in
-- the order their sync.Once operations take effect.
variable {Key Value : Type} [DecidableEq Key]
abbrev Cache (K V : Type) := K → Option V

def fetch (resolve : Key → Value) :
    List Key → Cache Key Value → List Value × List Key
  | [], _ => ([], [])
  | k :: ks, cache =>
    match cache k with
    | some v =>
      let (vs, calls) := fetch resolve ks cache
      (v :: vs, calls)
    | none =>
      let v := resolve k
      let (vs, calls) := fetch resolve ks (fun j => if j = k then some v else cache j)
      (v :: vs, k :: calls)

-- A cache hit returns the same vector as resolution. For each particular
-- alias the call trace contains exactly one miss if that alias was requested
-- and was not already cached.
theorem fetch_eq (resolve : Key → Value) (ks : List Key) (cache : Cache Key Value)
    (valid : ∀ k v, cache k = some v → v = resolve k) (key : Key) :
    (fetch resolve ks cache).1 = ks.map resolve ∧
    (fetch resolve ks cache).2.count key =
      if key ∈ ks ∧ cache key = none then 1 else 0 := by
  induction ks generalizing cache with
  | nil => simp [fetch]
  | cons k ks ih =>
    cases hit : cache k with
    | some v =>
      obtain ⟨values, calls⟩ := ih cache valid
      simp only [fetch, hit, values, calls, valid k v hit, List.map_cons]
      by_cases h : key = k <;> simp [h, hit]
    | none =>
      let next := fun j => if j = k then some (resolve k) else cache j
      have ok : ∀ j v, next j = some v → v = resolve j := by
        intro j v
        by_cases h : j = k
        · simp [next, h, eq_comm]
        · simpa [next, h] using valid j v
      obtain ⟨values, calls⟩ := ih next ok
      simp only [fetch, hit, List.map_cons]
      change (resolve k :: (fetch resolve ks next).1 = _) ∧
        (k :: (fetch resolve ks next).2).count key = _
      rw [values, List.count_cons, calls]
      by_cases h : key = k <;> simp [next, h, hit, Ne.symm]

-- Remap only the lookup index. A failure keeps the original response index.
variable {V E : Type}

def project (i : Nat) (r : Except E V) : Except (Nat × E) V :=
  match r with
  | .ok v => .ok v
  | .error e => .error (i, e)

-- A group is a subsequence of the response parents. Its index map
-- need only invert the original positions of that group's members.
theorem remap_eq {n m : Nat} (original : Fin m → Fin n)
    (index : Fin n → Option (Fin m))
    (inverse : ∀ j, index (original j) = some j)
    (values : Fin m → V) (errors : Fin m → Option E) (j : Fin m) :
    (index (original j)).map (fun k =>
      match errors k with
      | none => Except.ok (values k)
      | some e => .error ((original j).val, e)) =
    some (project (original j).val (match errors j with
      | none => .ok (values j)
      | some e => .error e)) := by
  rw [inverse, Option.map_some]
  cases errors j <;> rfl

#print axioms fetch_eq
#print axioms remap_eq
end Batch
