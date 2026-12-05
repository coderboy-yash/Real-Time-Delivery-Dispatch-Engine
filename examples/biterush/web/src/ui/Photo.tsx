import { useState } from "react";
import { DishArt, type DishKind } from "./DishArt";

/** A real food photo (Wikimedia Commons, free licences — see #/credits).
 *  Falls back to the drawn dish if the photo is missing. */
export function DishPhoto(props: { kind: DishKind; src?: string; alt: string; className?: string }) {
  const [broken, setBroken] = useState(false);
  if (broken) return <DishArt kind={props.kind} className={props.className} />;
  return (
    <img
      src={props.src ?? `/photos/${props.kind}.jpg`}
      alt={props.alt}
      loading="lazy"
      decoding="async"
      onError={() => setBroken(true)}
      className={`object-cover ${props.className ?? ""}`}
    />
  );
}
