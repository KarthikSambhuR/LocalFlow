// Create tiny ONNX graphs with constant outputs. The tests exercise ONNX
// Runtime's real input validation, cache handoff and vocabulary decoding.
const fs=require('fs')
const vocab=Array.from({length:7152},(_,i)=>'<unused'+i+'>')
Object.assign(vocab,{1:'<|nospeech|>',2:'<pad>',3:'<|endoftext|>',4:'<|startoftranscript|>',11:'<|noromanized|>',130:'<|ml|>',1153:'▁test'})
// Encode the few protobuf wire types needed for ModelProto and ValueInfo.

function u(n){return n<128?[n]:[(n&127)|128,...u(n>>>7)]}
function b(x){return typeof x==='string'?[...Buffer.from(x)]:x}
function f(i,x){return typeof x==='number'?[...u(i*8),...u(x)]:[...u(i*8+2),...u(b(x).length),...b(x)]}
function spec(name,type,shape){return [...f(1,name),...f(2,f(1,[...f(1,type),...f(2,shape.flatMap(d=>f(1,f(typeof d==='string'?2:1,d))))]))]}
function graph(path,ins,outs){
 let nodes=[],weights=[]
 for(let [name,type,shape] of outs){
 let dims=shape.map(x=>typeof x==='number'?x:1)
 let buf=Buffer.alloc(dims.reduce((x,y)=>x*y,1)*(type===9?1:type===7?8:4))
 if(name==='logits'){buf.writeFloatLE(4,4*1153);buf.writeFloatLE(2,4*130)}
 weights.push(...f(5,[...dims.flatMap(d=>f(1,d)),...f(2,type),...f(8,'c_'+name),...f(9,[...buf])]))
 nodes.push(...f(1,[...f(1,'c_'+name),...f(2,name),...f(4,'Identity')]))
 }
 let data=[...nodes,...f(2,'test'),...weights,...ins.flatMap(s=>f(11,spec(...s))),...outs.flatMap(s=>f(12,spec(...s)))]
 fs.writeFileSync(path+'.onnx',Buffer.from([...f(1,8),...f(7,data),...f(8,f(2,14))]))
}
for(let [dir,file] of [['q4','vocab.json'],['int8','bodhan_vocab.json'],['fp','tokens.txt']]){
 fs.mkdirSync(dir,{recursive:true});fs.writeFileSync(dir+'/'+file,dir==='fp'?vocab.map((w,i)=>w+' '+i).join('\n'):JSON.stringify(vocab))
 let feats=['feats',1,[1,128,'time']],hidden=['hidden',1,[1,1,1024]],ids=['input_ids',7,[1,'seq']],logits=['logits',1,[1,7152]]
 if(dir==='q4'){
 let cross=['cross_kv',1,[1,1]],kv=[24,2,8,'p',128]
 graph('q4/encoder',[feats],[hidden]);graph('q4/cross_kv',[hidden],[cross])
 graph('q4/decoder',[ids,['past_kv',1,kv],cross],[logits,['present_kv',1,[24,2,8,0,128]]])
 }else if(dir==='int8'){
 graph('int8/encoder',[feats],[['hidden_states',1,[1,1,1024]]]);graph('int8/decoder',[ids,['encoder_hidden_states',1,[1,1,1024]]],[logits])
 }else{
 let state=['enc_states',1,[1,1,1024]],mask=['enc_mask',9,[1,1]]
 graph('fp/encoder',[['x',1,[1,'time',128]],['x_len',7,[1]]],[state,['enc_len',7,[1]],mask])
 graph('fp/decoder',[['decoder_input_ids',6,[1,2]],['decoder_mems_list_0',1,[1,'t',1024]],state,mask],[logits,['next_decoder_mem_list_0',1,[1,1,1024]]])
 }
}
