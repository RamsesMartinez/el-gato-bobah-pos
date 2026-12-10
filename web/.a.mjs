import {open,shotDir} from './.lib.mjs';
const {b,p}=await open();
await p.waitForTimeout(2000);
await p.screenshot({path:shotDir+'01-login.png'});
console.log(await p.locator('body').innerText());
console.log(await p.locator('input').evaluateAll(e=>e.map(x=>x.name+'|'+x.type+'|'+x.placeholder)));
await b.close();
