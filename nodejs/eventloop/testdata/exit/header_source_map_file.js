// As header_source_map, for a map with no sourcesContent: the original source line is read from the
// original file (its lines ending in \r\n).
process.setSourceMapsEnabled(true);
require('./sm/thrower_file.js')();
