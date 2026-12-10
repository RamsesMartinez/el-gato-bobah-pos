import {login,shotDir,txt} from './.lib.mjs';
const {b,p}=await login();
await p.getByText('Pedidos',{exact:true}).first().tap(); await p.waitForTimeout(1500);
await p.getByText('Cerrados').tap(); await p.waitForTimeout(1500);
await p.screenshot({path:shotDir+'16-cerrados.png'});
await txt(p);
await b.close();
