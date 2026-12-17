/** Lets only so many tasks run at once. The others wait in their order. */
export class Slots {
  private readonly waiting: (() => void)[] = [];

  constructor(private free: number) {}

  /** Returns what gives the slot back. */
  async take(): Promise<() => void> {
    if (this.free > 0) {
      this.free--;
    } else {
      await new Promise<void>((resolve) => this.waiting.push(resolve));
    }
    let given = false;
    return () => {
      if (!given) {
        given = true;
        const next = this.waiting.shift();
        if (next) {
          next();
        } else {
          this.free++;
        }
      }
    };
  }
}
