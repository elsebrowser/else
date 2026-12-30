package engine

import (
	"testing"
)

func TestCanvasLinearGradient(t *testing.T) {
	interopScript(t, "<canvas width=3 height=1></canvas>", `
 const ctx=document.querySelector("canvas").getContext("2d");
 const g=ctx.createLinearGradient(0.5,0,2.5,0);
 ctx.fillStyle=g;
 g.addColorStop(1,"blue");
 g.addColorStop(0,"red");
 ctx.fillRect(0,0,3,1);
 const pixels=ctx.getImageData(0,0,3,1).data.join(",");
 if(pixels!=="255,0,0,255,128,0,128,255,0,0,255,255") throw Error(pixels);
 `)
}

func TestCanvasBitmap(t *testing.T) {
	interopScript(t, "<canvas width=4 height=3></canvas>", `
 const c=document.querySelector("canvas"), ctx=c.getContext("2d");
 if(!ctx || ctx.canvas!==c || c.getContext("2d")!==ctx || c.getContext("webgl")!==null) throw Error("context");
 ctx.fillStyle="green";
 ctx.fillRect(4,3,-4,-3);
 ctx.clearRect(0,0,1,1);
 c.toBlob(blob=>{
   if(!blob || !blob.size || blob.type!=="image/png") throw Error("PNG");
 });
 c.width=c.width;
 if(ctx.fillStyle!=="#000000") throw Error("resize");
 `)
}

func TestCanvasDrawImage(t *testing.T) {
	interopScript(t, "<canvas width=4 height=2></canvas>", `
 const c=document.querySelector("canvas"), ctx=c.getContext("2d");
 function pixel(x,y,expected) {
    const p=ctx.getImageData(x,y,1,1);
    if (!(p instanceof ImageData) || String(p.data)!==expected) throw Error(x+","+y+": "+p.data);
 }
 ctx.fillStyle="red"; ctx.fillRect(0,0,1,1);
 ctx.fillStyle="blue"; ctx.fillRect(1,0,1,1);
 ctx.drawImage(c,1,0);
 pixel(1,0,"255,0,0,255");
 pixel(2,0,"0,0,255,255");
 ctx.imageSmoothingEnabled=false;
 ctx.drawImage(c,3,0,-2,1,4,1,-4,1);
 pixel(0,1,"255,0,0,255");
 pixel(3,1,"0,0,255,255");
 ctx.clearRect(0,0,4,1);
 ctx.globalAlpha=0.5;
 ctx.translate(1,0);
 ctx.drawImage(c,-1,1,3,1,0,0,3,1);
 pixel(1,0,"0,0,0,0");
 pixel(2,0,"255,0,0,128");
 pixel(-1,0,"0,0,0,0");
 c.width=c.width;
 if(ctx.getTransform().e || ctx.globalAlpha!==1 || !ctx.imageSmoothingEnabled) throw Error("resize state");
 pixel(2,0,"0,0,0,0");
 `)
}

func TestCanvasDrawingState(t *testing.T) {
	interopScript(t, "<canvas width=5 height=5></canvas>", `
 const c=document.querySelector("canvas"), x=c.getContext("2d");
 const pixel=(i,j)=>String(x.getImageData(i,j,1,1).data);
 x.save();
 x.translate(1,1); x.rect(0,0,3,3); x.clip(); x.resetTransform();
 x.fillStyle="red"; x.fillRect(0,0,5,5);
 x.restore();
 if(pixel(0,0)!=="0,0,0,0" || pixel(2,2)!=="255,0,0,255") throw Error("clip");
 x.lineWidth=2; x.strokeStyle="blue"; x.strokeRect(1,1,3,3);
 if(pixel(0,0)!=="0,0,255,255" || pixel(2,2)!=="255,0,0,255") throw Error("stroke");
 x.globalCompositeOperation="source-in";
 x.fillRect(1,1,3,3);
 if(pixel(0,0)!=="0,0,0,0" || pixel(2,2)!=="0,0,0,255") throw Error("source-in");
 `)
}

func TestCanvasTransfer(t *testing.T) {
	interopScript(t, "<canvas width=2 height=1></canvas>", `
 const start = new OffscreenCanvas(2,1);
 let rejected = false;
 try { structuredClone({bad:()=>{}},{transfer:[start]}); } catch(e) { rejected = e.name==="DataCloneError"; }
 if (!rejected || start.width!==2) throw Error("failed transfer consumed source");
 const canvas = structuredClone(start,{transfer:[start]});
 const ctx = canvas.getContext("2d");
 if(start.width!==0 || canvas.width!==2 || ctx.canvas!==canvas) throw Error("ownership");
 ctx.fillStyle="red"; ctx.fillRect(0,0,2,1);
 const snapshot=canvas.transferToImageBitmap();
 ctx.clearRect(0,0,2,1);
 const out=document.querySelector("canvas").getContext("2d");
 out.drawImage(snapshot,0,0);
 if(String(out.getImageData(1,0,1,1).data)!=="255,0,0,255") throw Error("snapshot");
 snapshot.close();
 if(snapshot.width || snapshot.height) throw Error("closed bitmap");
 `)
}

func TestCanvasTransform(t *testing.T) {
	interopScript(t, "<canvas width=6 height=6></canvas>", `
 const c=document.querySelector("canvas"), ctx=c.getContext("2d");
 const empty=c.toDataURL();
 ctx.setTransform({m21:1,e:1});
 const copy=ctx.getTransform();
 copy.e=100;
 ctx.fillRect(0,0,2,2);
 const skewed=c.toDataURL();
 if(skewed===empty || !skewed.startsWith("data:image/png;base64,")) throw Error("skew");
 ctx.resetTransform();
 ctx.clearRect(0,0,6,6);
 ctx.fillRect(1,0,2,1);
 ctx.fillRect(2,1,2,1);
 if(c.toDataURL()!==skewed) throw Error("scanlines");
 ctx.clearRect(0,0,6,6);
 const p=new Path2D(), q=new Path2D();
 p.rect(0,0,2,2);
 q.addPath(p,{c:1,e:1});
 ctx.fill(q);
 if(c.toDataURL()!==skewed) throw Error("addPath");
 ctx.setTransform({a:Infinity});
 if(!ctx.getTransform().isIdentity) throw Error("infinite transform");
 `)
}
