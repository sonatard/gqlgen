namespace Delivery

-- The generated object allocates a group up front. Object.resolveLater
-- creates it at the first deferred field. Both call the same registration
-- function, which includes the field index and label in each job.
variable {Group Job : Type} (empty : Group) (add : Group → Job → Group)

def eager : List (Option Job) → Group → Group
  | [], g => g
  | none :: rest, g => eager rest g
  | some j :: rest, g => eager rest (add g j)

def lazyGroup : List (Option Job) → Option Group → Option Group
  | [], g => g
  | none :: rest, g => lazyGroup rest g
  | some j :: rest, g => lazyGroup rest (some (add (g.getD empty) j))

theorem group_eq (jobs : List (Option Job)) (g : Option Group) :
    (lazyGroup empty add jobs g).getD empty = eager add jobs (g.getD empty) := by
  induction jobs generalizing g with
  | nil => rfl
  | cons j rest ih => cases j <;> simp [lazyGroup, eager, ih]

-- A complete schedule preserves the label multiset. Equality is up to
-- permutation of patches, including their paths, payloads and errors.
theorem patches_perm {Label Patch : Type} (labels a b : List Label)
    (completeA : a.Perm labels) (completeB : b.Perm labels)
    (emit : Group → Label → Patch) (jobs : List (Option Job)) :
    (a.map (emit (eager add jobs empty))).Perm
      (b.map (emit ((lazyGroup empty add jobs none).getD empty))) := by
  rw [group_eq]
  exact (completeA.trans completeB.symm).map _

-- Once incremental delivery is active, each response advertises whether
-- patches remain. The countdown assumes no newly scheduled work.
-- A non-incremental response omits the flag and is outside this model.
def flags : Nat → List Bool
  | 0 => [false]
  | n + 1 => true :: flags n

theorem hasNext_eq (n : Nat) :
    flags n = List.replicate n true ++ [false] := by
  induction n with
  | zero => rfl
  | succ n ih => simp [flags, ih, List.replicate_succ]

-- A receive decision is fixed before comparison. None means channel
-- closure or cancellation. A present event may itself carry a null value.
variable {Ctx Event Data : Type}
abbrev Receive (Ctx Event : Type) := Option (Option Ctx × Event)
variable (marshal : Ctx → Event → Data)

-- The event context goes back to the transport. Marshaling uses the
-- caller's context. A missing event context falls back to that caller.
def stream (ctx : Ctx) : List (Receive Ctx Event) → List (Ctx × Data)
  | [] | none :: _ => []
  | some (c, v) :: rest => (c.getD ctx, marshal ctx v) :: stream ctx rest

def receive (ctx : Ctx) (r : Receive Ctx Event) : Ctx × Option Event :=
  match r with
  | none => (ctx, none)
  | some (none, v) => (ctx, some v)
  | some (some c, v) => (c, some v)

def pull (ctx : Ctx) : List (Receive Ctx Event) → List (Ctx × Data)
  | [] => []
  | r :: rest =>
    match receive ctx r with
    | (_, none) => []
    | (c, some v) => (c, marshal ctx v) :: pull ctx rest

theorem stream_eq (ctx : Ctx) (rs : List (Receive Ctx Event)) :
    pull marshal ctx rs = stream marshal ctx rs := by
  induction rs with
  | nil => rfl
  | cons r rest ih =>
    cases r with
    | none => rfl
    | some event =>
      obtain ⟨c,v⟩ := event
      cases c <;> simp [pull, receive, stream, ih]

#print axioms group_eq
#print axioms patches_perm
theorem stop_eq (ctx : Ctx) (before after : List (Receive Ctx Event)) :
    pull marshal ctx (before ++ none :: after) = pull marshal ctx before := by
  induction before with
  | nil => rfl
  | cons r rest ih =>
    simp only [List.cons_append, pull]
    cases receive ctx r with
    | mk c v => cases v <;> simp [ih]

#print axioms hasNext_eq
#print axioms stop_eq
#print axioms stream_eq
end Delivery
