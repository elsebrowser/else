package engine

import "testing"

func TestPeerConnection(t *testing.T) {
	logged, reported, _ := workerPage(t, `
 const equal = (got, want) => { if (got !== want) throw Error(got + " is not " + want); };
 const pc = new RTCPeerConnection({iceServers: [{urls: "stun:stun.example.org"}]});
 equal(String(pc), "[object RTCPeerConnection]");
 equal(pc.getConfiguration().iceServers.length, 1);
 pc.onicecandidate = () => console.log("candidate");
 const channel = pc.createDataChannel("test");
 equal(channel.label + channel.readyState, "testconnecting");
 equal(pc.localDescription, null);
 equal(Object.keys(window).includes("RTCPeerConnection"), false);
 for (const make of [() => RTCPeerConnection(), () => new RTCDataChannel(), () => new RTCPeerConnection(1)]) {
   let name; try { make(); } catch (e) { name = e.name; }
   equal(name, "TypeError");
 }
 (async () => {
   const fails = async promise => { try { await promise; return "resolved"; } catch (e) { return e.name; } };
   const names = [await fails(pc.createOffer()), await fails(pc.addIceCandidate())];
   pc.close();
   names.push(await fails(pc.createOffer()), channel.readyState, pc.connectionState);
   console.log(names.join());
 })();
 new Worker(URL.createObjectURL(new Blob(["postMessage(typeof RTCPeerConnection + typeof RTCDataChannel)"]))).onmessage = e => console.log(e.data);
 `, nil)
	expectLog(t, logged, reported, "OperationError,InvalidStateError,InvalidStateError,closed,closed", "undefinedundefined")
}
