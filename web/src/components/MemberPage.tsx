// The page that a designer makes, in small, as its last look saw it. A click opens it beside
// the chat.
import * as React from "react";

import { reveal } from "../format";
import { pageSource } from "../memberPage";
import type { MemberPage } from "../memberPage";
import { PictureImage } from "./Pictures";

export interface MemberPageProps {
  readonly sessionId: string;
  readonly page: MemberPage;
  /** The name of the member. */
  readonly title: string;
  /** Opens the page beside the chat, on the screen with this name. */
  readonly onOpen?: (size: string) => void;
}

export function MemberPageView({ sessionId, page, title, onOpen }: MemberPageProps): React.ReactElement {
  const shown = page.views.filter((view) => view.hash.length > 0);
  return (
    <section className="member-page" aria-label={`The page of ${title}`}>
      <p className="team-member-talk__who">{page.why.length > 0 ? "Its page could not be opened" : `Its page ${reveal(page.path)}, as it ${shown.length > 0 ? "looks now" : "looked last"}`}</p>
      {shown.length > 0 ? (
        <div className="check__pictures">
          {shown.map((view) => {
            const picture = { src: pageSource(sessionId, view), name: `${view.name}, ${view.width} wide`, width: view.across, height: view.down };
            return (
              <button key={view.name} type="button" className="look-picture" aria-label={`${picture.name}, open it beside the chat`} onClick={() => onOpen?.(view.name)}>
                <PictureImage picture={picture} className="look-picture__image" />
              </button>
            );
          })}
        </div>
      ) : null}
      {[...(page.why.length > 0 ? [page.why] : []), ...page.found].map((line, index) => (
        <p key={`${index}-${line}`} className="member-page__found">
          {reveal(line)}
        </p>
      ))}
      {page.notes.map((line, index) => (
        <p key={`${index}-${line}`} className="member-page__note">
          {reveal(line)}
        </p>
      ))}
    </section>
  );
}
