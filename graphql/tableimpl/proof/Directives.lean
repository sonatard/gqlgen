namespace Directives

-- A resolver can carry context, state, an error and a trace in its input
-- and output. Wrappers may skip next or invoke it more than once.
variable {R : Type}
abbrev Wrapper (R : Type) := R → R

-- Generated closures are nested with the last declaration outermost.
def generated (dirs : List (Wrapper R)) (base : R) : R :=
  dirs.reverse.foldr (fun wrap next => wrap next) base

-- tableimpl.chain wraps the current resolver in declaration order.
def chain (dirs : List (Wrapper R)) (base : R) : R :=
  dirs.foldl (fun next wrap => wrap next) base

theorem chain_eq (dirs : List (Wrapper R)) (base : R) :
    chain dirs base = generated dirs base := by
  induction dirs generalizing base with
  | nil => rfl
  | cons d ds ih =>
    change chain ds (d base) = _
    rw [ih]
    simp [generated, List.foldr_append]

-- tableimpl.run calls the last directive directly, avoiding its closure.
def run (dirs : List (Wrapper R)) (base : R) : R :=
  match dirs.reverse with
  | [] => base
  | outer :: rest => outer (chain rest.reverse base)

theorem run_eq (dirs : List (Wrapper R)) (base : R) :
    run dirs base = generated dirs base := by
  unfold run generated
  cases dirs.reverse <;> simp [chain_eq, generated]

-- Object directives are innermost. The query FIELD directive middleware
-- and the executor's resolver middleware surround field definitions.
theorem resolve_eq (obj field : List (Wrapper R)) (query middleware : Wrapper R)
    (base : R) :
    middleware (query (chain field (chain obj base))) =
      middleware (query (generated (obj ++ field) base)) := by
  rw [← chain_eq]
  simp [chain, List.foldl_append]

#print axioms chain_eq
#print axioms run_eq
#print axioms resolve_eq
end Directives
