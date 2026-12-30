// A peer connection with no network behind it. The worker has no sockets, so
// it never makes an offer or finds a candidate, and says so by rejecting. It
// must not return made-up session descriptions, certificates or addresses.
(() => {
    const handler = window.installIDBHandler, key = {};
    let shut;
    class RTCDataChannel extends EventTarget {
        #label; #options; #state = "connecting";
        static { shut = channel => { channel.#state = "closed"; }; }
        constructor(secret, label, options) {
            super();
            if (secret !== key) throw TypeError("Illegal constructor");
            this.#label = label;
            this.#options = options;
            this.binaryType = "arraybuffer";
            this.bufferedAmountLowThreshold = 0;
        }
        get label() { return this.#label; }
        get ordered() { return this.#options.ordered !== false; }
        get maxPacketLifeTime() { return this.#options.maxPacketLifeTime ?? null; }
        get maxRetransmits() { return this.#options.maxRetransmits ?? null; }
        get protocol() { return String(this.#options.protocol ?? ""); }
        get negotiated() { return !!this.#options.negotiated; }
        get id() { return this.negotiated ? this.#options.id : null; }
        get readyState() { return this.#state; }
        get bufferedAmount() { return 0; }
        send() { throw new DOMException("The data channel is not open", "InvalidStateError"); }
        close() { shut(this); }
    }
    for (const type of ["open", "bufferedamountlow", "error", "closing", "close", "message"]) handler(RTCDataChannel.prototype, type);

    class RTCPeerConnection extends EventTarget {
        #config; #closed = false; #channels = [];
        constructor(config) {
            super();
            if (config != null && Object(config) !== config) throw TypeError("Invalid configuration");
            this.#config = {iceServers: [], iceTransportPolicy: "all", bundlePolicy: "balanced", rtcpMuxPolicy: "require", iceCandidatePoolSize: 0, ...config};
        }
        #check() {
            if (this.#closed) throw new DOMException("The peer connection is closed", "InvalidStateError");
        }
        #unavailable() {
            this.#check();
            throw new DOMException("Else does not support WebRTC connections", "OperationError");
        }
        get signalingState() { return this.#closed ? "closed" : "stable"; }
        get connectionState() { return this.#closed ? "closed" : "new"; }
        get iceConnectionState() { return this.#closed ? "closed" : "new"; }
        get iceGatheringState() { return "new"; }
        get canTrickleIceCandidates() { return null; }
        get sctp() { return null; }
        getConfiguration() { return {...this.#config}; }
        createDataChannel(label, options) {
            if (!arguments.length) throw TypeError("Missing label");
            this.#check();
            const channel = new RTCDataChannel(key, String(label), {...options});
            this.#channels.push(channel);
            return channel;
        }
        async createOffer() { this.#unavailable(); }
        async createAnswer() {
            this.#check();
            throw new DOMException("There is no remote offer to answer", "InvalidStateError");
        }
        async setLocalDescription() { this.#unavailable(); }
        async setRemoteDescription() { this.#unavailable(); }
        async addIceCandidate() {
            this.#check();
            throw new DOMException("There is no remote description", "InvalidStateError");
        }
        async getStats() { return new Map(); }
        getSenders() { return []; }
        getReceivers() { return []; }
        getTransceivers() { return []; }
        close() {
            this.#closed = true;
            this.#channels.splice(0).forEach(shut);
        }
    }
    for (const name of ["localDescription", "currentLocalDescription", "pendingLocalDescription", "remoteDescription", "currentRemoteDescription", "pendingRemoteDescription"])
        Object.defineProperty(RTCPeerConnection.prototype, name, {configurable: true, enumerable: true, get: () => null});
    for (const type of ["negotiationneeded", "icecandidate", "icecandidateerror", "signalingstatechange", "iceconnectionstatechange", "icegatheringstatechange", "connectionstatechange", "track", "datachannel"])
        handler(RTCPeerConnection.prototype, type);
    for (const [name, value] of Object.entries({RTCPeerConnection, RTCDataChannel}))
        Object.defineProperty(window, name, {value, writable: true, configurable: true});
})();
