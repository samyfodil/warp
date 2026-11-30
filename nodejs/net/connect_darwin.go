package net

// armBeforeConnect arms a connecting socket's watcher before connect(2). XNU completes a loopback
// handshake on its input thread after connect returns, and a kqueue filter added after that fires
// behind the listener's, so a loop thread delayed between the two (a loaded machine) would see the
// server's accept before the client's connect. Armed first, the client's filter fires when the
// SYN-ACK arrives, ahead of the ACK that readies the listener: the order node sees.
const armBeforeConnect = true
