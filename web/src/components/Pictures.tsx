// The pictures of a message: the small one, and the large one after a click.
import * as React from "react";

import { pictureData } from "../pictures";
import type { ShownPicture } from "../pictures";
import { Dialog } from "./Dialog";

/** PictureImage has its size before it is loaded, so nothing jumps. */
export function PictureImage({ picture, className }: { readonly picture: ShownPicture; readonly className: string }): React.ReactElement {
  const stored = !picture.src.startsWith("data:");
  const [loaded, setLoaded] = React.useState<{ readonly from: string; readonly src: string } | null>(null);
  React.useEffect(() => {
    if (!stored) {
      return undefined;
    }
    let left = false;
    void pictureData(picture.src).then(
      (src) => {
        if (!left) {
          setLoaded({ from: picture.src, src });
        }
      },
      () => undefined, // its name stays in its place
    );
    return () => {
      left = true;
    };
  }, [picture.src, stored]);
  const src = !stored ? picture.src : loaded?.from === picture.src ? loaded.src : undefined;
  return (
    <img
      className={className}
      {...(src === undefined ? {} : { src })}
      alt={picture.name}
      {...(picture.width > 0 && picture.height > 0 ? { width: picture.width, height: picture.height } : {})}
    />
  );
}

export function PictureDialog({ picture, onClose }: { readonly picture: ShownPicture; readonly onClose: () => void }): React.ReactElement {
  return (
    <Dialog title={picture.name} onClose={onClose}>
      <PictureImage picture={picture} className="picture-large" />
    </Dialog>
  );
}
