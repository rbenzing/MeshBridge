import { useEffect, useRef } from 'react';

/** Whether the component is still there, for what comes back from a request later. */
export function useMounted() {
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  return mounted;
}
