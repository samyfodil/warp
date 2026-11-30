// Writes rootcerts.pem: node's bundled root certificates (src/node_root_certs.h, Mozilla's CA
// store), as the node running this reports them. Run with the node release this layer ports:
//
//	node rootcerts.gen.js > rootcerts.pem
'use strict';
process.stdout.write(require('tls').rootCertificates.join('\n') + '\n');
