// The pictures of a message: the small one, and the large one after a click.
import * as React from "react";

import type { ShownPicture } from "../pictures";
import { Dialog } from "./Dialog";

/** PictureImage has its size before it is loaded, so nothing jumps. */
export function PictureImage({ picture, className }: { readonly picture: ShownPicture; readonly className: string }): React.ReactElement {
  return (
    <img
      className={className}
      src={picture.src}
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
