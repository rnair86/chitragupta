// A section menu dismissed while its move is saving stays closed, unless it is opened again.
// Every close and open fires `beforetoggle` except the silent close when its card moves in the DOM.
export function watchMenuDismissal(moveButtonId: string) {
  const menu = document.getElementById(moveButtonId)?.closest<HTMLElement>('[popover]');
  const watch = new AbortController();
  let dismissed = false;
  menu?.addEventListener(
    'beforetoggle',
    (event) => (dismissed = (event as ToggleEvent).newState === 'closed'),
    { signal: watch.signal }
  );
  return {
    // Focuses the move button again, or the menu button if the person had closed the menu.
    restoreFocus(focusMoveButton: () => void) {
      if (!dismissed) {
        focusMoveButton();
      } else if (document.activeElement === document.body) {
        // The card moved after the menu closed, taking focus off its button.
        document
          .querySelector<HTMLElement>(`[popovertarget="${menu?.id}"]`)
          ?.focus({ preventScroll: true });
      }
    },
    stop: () => watch.abort()
  };
}
