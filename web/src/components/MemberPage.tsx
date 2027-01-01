// The page that a designer makes, as its last look saw it. A click on a part of the
// picture asks for a change of it.
import * as React from "react";

import type { WebClient } from "../api";
import { reveal } from "../format";
import { partAt, pickOf, placeOf, readParts } from "../memberPage";
import type { MemberPage, PagePart, PageView } from "../memberPage";
import type { Picked } from "../pick";
import type { ShownPicture } from "../pictures";
import { Dialog } from "./Dialog";
import { PictureImage } from "./Pictures";
import { TellBox } from "./TellBox";

export interface MemberPageProps {
  readonly client: Pick<WebClient, "teamPageParts">;
  readonly sessionId: string;
  readonly page: MemberPage;
  /** The name of the member. */
  readonly title: string;
  /** Names the box for the words, so that they stay while it is closed. */
  readonly box: string;
  /** Somebody reads a message now. */
  readonly hears: boolean;
  readonly onTell: (text: string, pick: Picked | null) => Promise<void>;
}

function pictureOf(sessionId: string, view: PageView): ShownPicture {
  return { src: `/api/sessions/${encodeURIComponent(sessionId)}/team/pages/${view.hash}`, name: `${view.name}, ${view.width} wide`, width: view.across, height: view.down };
}

function partWords(part: PagePart): string {
  const text = reveal(part.text);
  return text.length > 0 ? `${text} (${reveal(part.element)})` : reveal(`${part.element}${part.name}`);
}

function PageDialog(props: MemberPageProps & { readonly view: PageView; readonly onClose: () => void }): React.ReactElement {
  const { client, sessionId, view } = props;
  const [parts, setParts] = React.useState<readonly PagePart[]>([]);
  const [over, setOver] = React.useState<PagePart | null>(null);
  const [chosen, setChosen] = React.useState<PagePart | null>(null);
  React.useEffect(() => {
    let here = true;
    client.teamPageParts?.(sessionId, view.hash).then(
      (body) => {
        if (here) {
          setParts(readParts(body));
        }
      },
      () => undefined, // the picture can still be seen, and words still go
    );
    return () => {
      here = false;
    };
  }, [client, sessionId, view.hash]);
  const at = (event: React.MouseEvent<HTMLDivElement>): PagePart | null => {
    const place = event.currentTarget.getBoundingClientRect();
    return partAt(parts, view, (event.clientX - place.left) / place.width, (event.clientY - place.top) / place.height);
  };
  const canPick = props.hears && parts.length > 0;
  return (
    <Dialog title={`The page ${reveal(props.page.path)}, ${view.name}`} onClose={props.onClose}>
      <div className="page-shot">
        <div
          className={canPick ? "page-shot__frame page-shot__frame--pick" : "page-shot__frame"}
          onMouseMove={(event: React.MouseEvent<HTMLDivElement>) => setOver(canPick ? at(event) : null)}
          onMouseLeave={() => setOver(null)}
          onClick={(event: React.MouseEvent<HTMLDivElement>) => {
            if (canPick) {
              setChosen(at(event));
            }
          }}
        >
          <PictureImage picture={pictureOf(sessionId, view)} className="page-shot__image" />
          {over !== null && over !== chosen ? <span className="page-shot__part" style={placeOf(over, view)} /> : null}
          {chosen !== null ? <span className="page-shot__part page-shot__part--chosen" style={placeOf(chosen, view)} /> : null}
        </div>
      </div>
      {props.hears ? (
        <div className="page-shot__ask">
          <p className="page-shot__about" aria-live="polite">
            {chosen !== null ? (
              <>
                About: {partWords(chosen)}{" "}
                <button type="button" className="team-link" onClick={() => setChosen(null)}>
                  The whole page
                </button>
              </>
            ) : canPick ? (
              "Click what should change, or write about the whole page."
            ) : (
              "Write what should change."
            )}
          </p>
          <TellBox id={props.box} to={props.title} onTell={(text) => props.onTell(text, chosen === null ? null : pickOf(chosen)).then(props.onClose)} />
        </div>
      ) : (
        <p className="page-shot__about">Nobody reads a message now.</p>
      )}
    </Dialog>
  );
}

export function MemberPageView(props: MemberPageProps): React.ReactElement {
  const { page } = props;
  const [opened, setOpened] = React.useState<PageView | null>(null);
  const shown = page.views.filter((view) => view.hash.length > 0);
  return (
    <section className="member-page" aria-label={`The page of ${props.title}`}>
      <p className="team-member-talk__who">{page.why.length > 0 ? "Its page could not be opened" : `Its page ${reveal(page.path)}, as it ${shown.length > 0 ? "looks now" : "looked last"}`}</p>
      {shown.length > 0 ? (
        <div className="check__pictures">
          {shown.map((view) => {
            const picture = pictureOf(props.sessionId, view);
            return (
              <button key={view.name} type="button" className="look-picture" aria-label={`${picture.name}, open it large`} onClick={() => setOpened(view)}>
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
      {opened !== null ? <PageDialog {...props} view={opened} onClose={() => setOpened(null)} /> : null}
    </section>
  );
}
