// What stands before the app: without a key of the running server there is only
// the way back in.
import * as React from "react";
import { signIn, whenLinkOpened, whenSignedOut } from "../key";
import { LoadingApp, SignedOut } from "./StateViews";

export function SignIn({ children }: { readonly children: React.ReactNode }): React.ReactElement {
  const [state, setState] = React.useState<"loading" | "in" | "out">("loading");
  React.useEffect(() => {
    whenSignedOut(() => setState("out"));
    void signIn().then((ok) => setState((now) => (now === "loading" ? (ok ? "in" : "out") : now)));
  }, []);
  React.useEffect(() => {
    if (state !== "out") {
      return undefined;
    }
    // The page starts again with the new key.
    return whenLinkOpened(() => {
      void signIn().then((ok) => {
        if (ok) {
          window.location.reload();
        }
      });
    });
  }, [state]);
  if (state === "loading") {
    return <LoadingApp />;
  }
  return state === "out" ? <SignedOut /> : <>{children}</>;
}
