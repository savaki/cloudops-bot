export interface TimeoutCallbacks {
  onWarning: () => void;
  onShutdown: () => void;
}

export class TimeoutManager {
  private lastActivity: Date;
  private warningTimeout: NodeJS.Timeout | null = null;
  private shutdownTimeout: NodeJS.Timeout | null = null;
  private warningIssued = false;

  private readonly warnAfterMs: number;
  private readonly shutdownAfterWarningMs: number;
  private readonly callbacks: TimeoutCallbacks;

  constructor(
    callbacks: TimeoutCallbacks,
    warnAfterMinutes = 25,
    shutdownAfterWarningMinutes = 5
  ) {
    this.callbacks = callbacks;
    this.warnAfterMs = warnAfterMinutes * 60 * 1000;
    this.shutdownAfterWarningMs = shutdownAfterWarningMinutes * 60 * 1000;
    this.lastActivity = new Date();
    this.startTimers();
  }

  /**
   * Reset the inactivity timer. Call this when user sends a message.
   */
  resetTimer(): void {
    this.lastActivity = new Date();
    this.warningIssued = false;
    this.clearTimeouts();
    this.startTimers();
    console.log("Inactivity timer reset");
  }

  /**
   * Get time remaining until warning (in milliseconds).
   */
  getTimeUntilWarning(): number {
    const elapsed = Date.now() - this.lastActivity.getTime();
    return Math.max(0, this.warnAfterMs - elapsed);
  }

  /**
   * Check if warning has been issued.
   */
  hasWarningBeenIssued(): boolean {
    return this.warningIssued;
  }

  /**
   * Stop all timers. Call before shutdown.
   */
  stop(): void {
    this.clearTimeouts();
    console.log("Timeout manager stopped");
  }

  private startTimers(): void {
    // Set warning timer
    this.warningTimeout = setTimeout(() => {
      this.warningIssued = true;
      console.log("Inactivity warning triggered");
      this.callbacks.onWarning();

      // Set shutdown timer after warning
      this.shutdownTimeout = setTimeout(() => {
        console.log("Inactivity shutdown triggered");
        this.callbacks.onShutdown();
      }, this.shutdownAfterWarningMs);
    }, this.warnAfterMs);
  }

  private clearTimeouts(): void {
    if (this.warningTimeout) {
      clearTimeout(this.warningTimeout);
      this.warningTimeout = null;
    }
    if (this.shutdownTimeout) {
      clearTimeout(this.shutdownTimeout);
      this.shutdownTimeout = null;
    }
  }
}
