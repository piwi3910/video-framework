// bundle.js reads React from the global scope. This module must be imported before it:
// imports are hoisted, so setting the global next to the bundle import would run too late.
import * as React from 'react';

Object.assign(globalThis, { React });
