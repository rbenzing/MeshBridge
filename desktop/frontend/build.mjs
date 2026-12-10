import {build} from 'esbuild';
import {mkdir,copyFile,rm} from 'node:fs/promises';
await rm('dist',{recursive:true,force:true});await mkdir('dist');
await build({entryPoints:['src/main.tsx'],bundle:true,minify:true,outfile:'dist/app.js',platform:'browser',target:['chrome105','safari15'],define:{'process.env.NODE_ENV':'"production"'}});
await copyFile('index.html','dist/index.html');await copyFile('src/style.css','dist/style.css');
