import { flushSync } from 'react-dom';

type Direction = 'forward' | 'back';

export function changeScreen(direction: Direction, update: () => void): Promise<void> {
  if (!document.startViewTransition || window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
    update();
    return Promise.resolve();
  }

  document.documentElement.dataset.slide = direction;
  const transition = document.startViewTransition(() => flushSync(update));
  // A second navigation can skip the animation. The state update still runs.
  void transition.ready.catch(() => {});
  return transition.updateCallbackDone;
}
