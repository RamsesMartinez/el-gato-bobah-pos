import { chromium } from 'playwright';
import fs from 'fs';
const log = fs.readFileSync('/tmp/claude-1000/s/647393422037/scratchpad/nw110.log','utf8');
const pw = /contraseña (\S+)/.exec(log.split('\n').slice(-12).join('\n'))[1];
const pin = /PIN (\S+)/.exec(log.split('\n').slice(-12).join('\n'))[1];
export const shotDir='/home/ramy/git/egb-110-cobrar-sin-arqueo/web/test-results/110-ux/';
export async function open(){
  const b = await chromium.launch();
  const ctx = await b.newContext({viewport:{width:1024,height:600},hasTouch:true});
  const p = await ctx.newPage();
  await p.goto('http://localhost:3010');
  return {b,ctx,p,pw,pin};
}
export async function login(){
  const o=await open(); const {p}=o;
  await p.fill('input[placeholder="usuario@empresa"]','admin@gatobobah');
  await p.fill('input[type=password]',pw);
  await p.getByRole('button',{name:'Entrar'}).tap();
  await p.waitForURL('**/pos',{timeout:15000});
  await p.waitForTimeout(1500);
  return o;
}
export const txt=async p=>console.log(await p.locator('body').innerText());
