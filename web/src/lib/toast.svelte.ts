class Toasts {
  message = $state<string | null>(null);
  private timer: ReturnType<typeof setTimeout> | null = null;

  show(msg: string, ms = 3500) {
    this.message = msg;
    if (this.timer) clearTimeout(this.timer);
    this.timer = setTimeout(() => (this.message = null), ms);
  }
}

export const toast = new Toasts();
