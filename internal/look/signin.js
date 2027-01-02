// Fills the sign-in form of the page and sends it, like a user who types. It runs in the
// world of page.js and answers what was missing, or nothing.
(function (user, password) {
  const shown = (el) => !el.disabled && !el.readOnly && el.checkVisibility({ opacityProperty: true, visibilityProperty: true });
  const secret = [...document.querySelectorAll("input[type=password]")].find(shown);
  if (!secret) return "the page has no field for a password";
  const form = secret.form, around = form || document;
  const fields = [...around.querySelectorAll("input")].filter((el) => shown(el) && /^(text|email|tel|)$/.test(el.getAttribute("type") || ""));
  const before = fields.filter((el) => el.compareDocumentPosition(secret) & Node.DOCUMENT_POSITION_FOLLOWING);
  const name = before.at(-1) || fields[0];
  if (!name && user) return "the page has no field for the user";
  const type = (el, text) => {
    el.focus();
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value").set.call(el, text);
    el.dispatchEvent(new Event("input", { bubbles: true }));
    el.dispatchEvent(new Event("change", { bubbles: true }));
  };
  if (name) type(name, user);
  type(secret, password);
  // The page gets a turn first: many open the button only now.
  setTimeout(() => {
    const buttons = [...around.querySelectorAll("button,input[type=submit]")].filter(shown);
    const after = buttons.filter((el) => secret.compareDocumentPosition(el) & Node.DOCUMENT_POSITION_FOLLOWING);
    const send = (form && buttons.find((el) => el.type === "submit")) || after[0];
    if (send) send.click();
    else if (form) form.requestSubmit();
  }, 100);
  return "";
})
