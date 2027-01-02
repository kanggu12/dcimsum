// A page whose code comes when the page is first wanted.
//
// React.lazy does the same, but once the stand-in has been drawn React keeps what it waited for
// back until 300 ms have passed, against flicker. A page's code is here in some 20 ms, so each
// first opening stood on its skeleton for 300 ms more, and asked for its data only after that.
import { useEffect, useState, type ComponentType, type ReactNode } from "react";
import { Away, readAgain, reload } from "./Broken";
import { SkeletonPage } from "./Skeleton";

// load brings the code ahead of time; a second call waits for the first.
export type LaterPage<P> = ComponentType<P> & { load: () => Promise<void> };

// meanwhile stands in its place until then: the skeleton of a page, unless it is a part of one. One that shows what it is given
// makes it of that.
//
// instead is for a part of a form: what does its work where the code does not come. The page is not read again for such a part,
// and no note takes its place, as either would take away what is typed beside it.
export function later<P extends object>(
  from: () => Promise<{ default: ComponentType<P> }>,
  meanwhile: ReactNode | ((props: P) => ReactNode) = <SkeletonPage />,
  instead?: (props: P) => ReactNode,
): LaterPage<P> {
  let Here: ComponentType<P> | undefined;
  let asked: Promise<void> | undefined;
  // That the code did not come, once a person has been told so.
  let told: { error: unknown } | undefined;
  const load = () =>
    (asked ??= from().then(
      (m) => {
        Here = m.default;
      },
      (error) => {
        // The next one that is drawn asks again.
        if (instead) asked = undefined;
        throw error;
      },
    ));
  function Later(props: P) {
    const [, setCome] = useState(() => !!Here);
    const [failed, setFailed] = useState<{ error: unknown } | null>(null);
    useEffect(() => {
      if (Here) {
        // Come between the first drawing and now, if that was the skeleton.
        setCome(true);
        return;
      }
      // The person may have gone elsewhere before it came.
      let on = true;
      const fail = (error: unknown) => {
        if (!on) return;
        told = { error };
        setFailed(told);
      };
      if (told) {
        // It did not come before, and a browser keeps that answer for as long as the page is
        // open: the whole page is read again, if the server answers. Only for a person who saw
        // the note, went elsewhere and came back: without that a script that never comes would
        // have the page read again for ever.
        const { error } = told;
        void reload(() => on).then((again) => again || fail(new Away(String(error))));
      } else {
        load().then(
          () => on && setCome(true),
          // The skeleton stays while the page is read again.
          async (error) => {
            if (instead) return void (on && setFailed({ error }));
            const again = on && (await readAgain(() => on));
            if (on && again !== true) fail(again === "away" ? new Away(String(error)) : error);
          },
        );
      }
      return () => {
        on = false;
      };
    }, []);
    if (failed && instead) return <>{instead(props)}</>;
    // Thrown while drawing, so that the boundary around the page says it (Broken).
    if (failed) throw failed.error;
    return Here ? <Here {...props} /> : <>{typeof meanwhile === "function" ? meanwhile(props) : meanwhile}</>;
  }
  return Object.assign(Later, { load });
}
