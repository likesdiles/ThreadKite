function(parentOrigin){
  if (window.parent === window) return
  navigator.serviceWorker?.addEventListener('message',event=>{
    if(event.source===navigator.serviceWorker.controller&&event.data?.type==='threadline-asset'&&event.ports.length===1)
      window.parent.postMessage(event.data,parentOrigin,[event.ports[0]])
  })
  let active=false, mark
  function clear(){mark?.remove();mark=null}
  function send(data){window.parent.postMessage(data,parentOrigin)}
  window.addEventListener('message', event=>{
    if(event.origin!==parentOrigin||event.source!==window.parent||event.data?.type!=='threadline-pick')return
    active=event.data.active===true
    clear()
    send({type:'threadline-ready',active})
  })
  window.addEventListener('click',event=>{
    if(!active||!event.isTrusted)return
    event.preventDefault();event.stopImmediatePropagation()
    const el=event.target
    if(!(el instanceof Element))return
    const box=el.getBoundingClientRect()
    const style=getComputedStyle(el)
    clear()
    mark=document.createElement('div')
    Object.assign(mark.style,{position:'fixed',pointerEvents:'none',zIndex:'2147483647',outline:'2px solid #5355ee',background:'#5355ee20',left:box.left+'px',top:box.top+'px',width:box.width+'px',height:box.height+'px'})
    document.body.append(mark)
    active=false
    const selector=el.localName+(el.id?'#'+CSS.escape(el.id):Array.from(el.classList).slice(0,3).map(x=>'.'+CSS.escape(x)).join(''))
    send({type:'threadline-element',selector:selector.slice(0,180),path:location.pathname.slice(0,200),width:Math.round(box.width),height:Math.round(box.height),color:style.color,font:style.fontSize})
  },true)
}
