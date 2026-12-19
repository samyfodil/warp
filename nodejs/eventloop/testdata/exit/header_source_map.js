// A fatal exception from a module with a source map, while source maps are on: the report's source
// line is the original source's (getSourceMapErrorSource): its path and line, the line, a caret under
// the mapped column of the throw (a tab kept a tab, wide characters two spaces) and a blank line; the
// stack's frames are mapped, the function by its original name.
process.setSourceMapsEnabled(true);
require('./sm/thrower.js')();
