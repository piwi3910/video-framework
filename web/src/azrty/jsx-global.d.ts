import type { JSX as ReactJSX } from 'react';

// components.d.ts was written for React 18, which had a global JSX namespace.
declare global {
  namespace JSX {
    type Element = ReactJSX.Element;
  }
}
