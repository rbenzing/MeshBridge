// Development-only component gallery (docs/ux/07-implementation-plan.md §8.2). Built by `node build.mjs --gallery`
// into dist-gallery/; never imported by the app and never embedded in the Wails build.
import React from 'react';
import {createRoot} from 'react-dom/client';
import {Icon} from '../ui/Icon';
import {icons,type IconName} from '../ui/icons';
import './gallery.css';

function Gallery(){
 return <main className="gallery">
  <h1>MeshBridge component gallery</h1>
  <section aria-labelledby="g-icons">
   <h2 id="g-icons">Icons</h2>
   <p>Lucide subset vendored from third_party/lucide (ISC), rendered at 16 px and 20 px.</p>
   <ul className="gallery-icons">{(Object.keys(icons) as IconName[]).map(name=><li key={name}><Icon name={name}/><Icon name={name} size={20}/><code>{name}</code></li>)}</ul>
  </section>
 </main>;
}

const root=document.getElementById('root');if(!root)throw Error('Missing gallery root');createRoot(root).render(<Gallery/>);
