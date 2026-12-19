// A tiny history-API router.
class Router {
  path = $state(location.pathname);

  constructor() {
    addEventListener('popstate', () => (this.path = location.pathname));
  }

  go(to: string, replace = false) {
    if (to === location.pathname) return;
    if (replace) history.replaceState(null, '', to);
    else history.pushState(null, '', to);
    this.path = to;
    scrollTo(0, 0);
  }
}

export const router = new Router();

/** Use on <a> elements: navigates in-app on plain left clicks. */
export function link(node: HTMLAnchorElement) {
  const onClick = (e: MouseEvent) => {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    const href = node.getAttribute('href');
    if (!href || !href.startsWith('/')) return;
    e.preventDefault();
    router.go(href);
  };
  node.addEventListener('click', onClick);
  return { destroy: () => node.removeEventListener('click', onClick) };
}
