/** Pure operation fencing for auth; AbortController cancellation is only advisory. */
export type AuthOperationKind = 'restore' | 'login' | 'logout';
export type AuthOperation = {
  readonly kind: AuthOperationKind;
  readonly generation: number;
  readonly intent: number;
  readonly controller: AbortController;
};
export type RevokedAuthState = { user: null; loading: false; error: null };

export class AuthOperationGate {
  private generation = 0;
  private intent = 0;
  private active: AuthOperation | null = null;
  private completed = new WeakSet<AuthOperation>();

  begin(kind: AuthOperationKind): AuthOperation | null {
    // A background session check must never cancel a credential operation.
    if (kind === 'restore' && this.active && this.active.kind !== 'restore') return null;
    this.active?.controller.abort();
    this.generation += 1;
    this.intent += 1;
    const operation = { kind, generation: this.generation, intent: this.intent, controller: new AbortController() };
    this.active = operation;
    return operation;
  }

  isCurrent(operation: AuthOperation): boolean {
    return this.active === operation && operation.generation === this.generation && operation.intent === this.intent
      && !operation.controller.signal.aborted && !this.completed.has(operation);
  }

  /** A login's own 401 revokes restoration but must still expose its safe error. */
  canReportLoginFailure(operation: AuthOperation): boolean {
    return operation.kind === 'login' && operation.intent === this.intent
      && !operation.controller.signal.aborted && !this.completed.has(operation);
  }

  revoke(): RevokedAuthState {
    this.generation += 1;
    if (this.active?.kind === 'restore') {
      this.active.controller.abort();
      this.active = null;
    }
    // Do not abort login/logout response bodies: their 401 error still needs parsing.
    return { user: null, loading: false, error: null };
  }

  finish(operation: AuthOperation) {
    this.completed.add(operation);
    if (this.active === operation) this.active = null;
  }

  /** Logout success, a newer explicit intent, or unmount cancels every old result. */
  cancel() {
    this.generation += 1;
    this.intent += 1;
    this.active?.controller.abort();
    this.active = null;
  }
}
