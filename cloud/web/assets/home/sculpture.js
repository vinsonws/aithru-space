import * as T from "./vendor/three.module.min.js";
const PI = Math.PI;
const vertex = `
 varying vec3 N;
 varying vec3 P;
 void main(){
   N=normalMatrix*normal;
   P=position;
   gl_Position=projectionMatrix*modelViewMatrix*vec4(position,1.);
 }
`;
const fragment = `
 varying vec3 N;
 varying vec3 P;
 uniform vec3 tint;
 uniform float finish;
 float grain(vec3 x){return fract(sin(dot(x,vec3(34.12,172.43,19.7)))*19081.352);}
 float sun(vec3 n,vec3 l,float power){return pow(max(0.,dot(n,normalize(l))),power);}
 void main(){
  vec3 n=normalize(N);
  float graininess=grain(floor(P*185.0))-.5;
  vec3 norm=normalize(n+(P-vec3(0.,0.,0.))*vec3(.112,.12,.085)+vec3(graininess*.039));
  float d=dot(norm,normalize(vec3(-.48,.78,.49)));
  float v=clamp(norm.z,0.,1.);
  float fres=pow(1.-v,3.);
  vec3 base=tint;
  vec3 dark=mix(base*vec3(.42,.34,.59),vec3(.029,.021,.07),.085);
  vec3 pig=mix(dark,base,smoothstep(-.92,.41,d));
  pig*=.94+.08*norm.y+.035*norm.z;
  pig+=base*.17*sun(norm,vec3(-.14,.74,.87),2.);
  float box= .25*sun(norm,vec3(-.45,.8,.83),15.)+.29*sun(norm,vec3(-.49,.65,.83),56.);
  box+=.17*sun(norm,vec3(-.83,.25,.51),32.)+.26*sun(norm,vec3(.48,.75,-.04),23.);
  box+=.16*sun(norm,vec3(.53,.25,.4),34.)+.17*sun(norm,vec3(.75,.26,.25),32.);
  box+=.11*sun(norm,vec3(-.7,-.92,.26),46.)+.19*sun(norm,vec3(0.,1.,.43),52.);
  box+=.38*fres*(.5+.39*norm.y);
  pig=mix(pig,vec3(1.),clamp(box*finish,0.,1.));
  pig+=vec3(graininess*(.021+.055*box));
  gl_FragColor=vec4(clamp(pig,0.,1.),1.);
 }
`;
const colors = {
  royal: "#1449f9",
  sky: "#00c9ef",
  leaf: "#18d761",
  blue: "#2674ff",
  iris: "#853aea",
  amber: "#ff9215",
  ice: "#07cade",
  snow: "#ffffff",
  pearl: "#ecf1ff",
  aqua: "#12cee9",
};
function mat(key, finish = 1) {
  let tint = new T.Color(colors[key] || key).convertLinearToSRGB();
  return new T.ShaderMaterial({
    uniforms: { tint: { value: tint }, finish: { value: finish } },
    vertexShader: vertex,
    fragmentShader: fragment,
  });
}
function add(parent, geom, k, x = 0, y = 0, z = 0, finish = 1) {
  const el = new T.Mesh(geom, mat(k, finish));
  el.position.set(x, y, z);
  parent.add(el);
  return el;
}
function ball(gr, k, x, y, z, r) {
  return add(gr, new T.SphereGeometry(r, 42, 28), k, x, y, z);
}
function rod(gr, k, x, y, z, len, r, angle = 0) {
  let el = add(
    gr,
    new T.CapsuleGeometry(r, Math.max(0.01, len - 2 * r), 14, 36),
    k,
    x,
    y,
    z,
  );
  el.rotation.z = angle + PI * 0.5;
  return el;
}
function block(gr, k, path, x, y, z, depth, rad) {
  const geom = new T.ExtrudeGeometry(path, {
    depth: Math.max(0.001, depth - 2 * rad),
    bevelEnabled: true,
    bevelThickness: rad,
    bevelSize: rad,
    bevelSegments: 12,
    curveSegments: 18,
    steps: 1,
  });
  geom.center();
  const vertices = new Map(),
    idx = [],
    coords = [],
    v = geom.attributes.position;
  for (let i = 0; i < v.count; i++) {
    let x = v.getX(i),
      y = v.getY(i),
      z = v.getZ(i),
      key = [x, y, z].map((q) => Math.round(q * 20000)).join("/");
    if (!vertices.has(key)) {
      vertices.set(key, coords.length / 3);
      coords.push(x, y, z);
    }
    idx.push(vertices.get(key));
  }
  const smooth = new T.BufferGeometry();
  smooth.setAttribute("position", new T.Float32BufferAttribute(coords, 3));
  smooth.setIndex(idx);
  smooth.computeVertexNormals();
  geom.dispose();
  return add(gr, smooth, k, x, y, z);
}
function rounded(poly, amount) {
  let shape = new T.Shape(),
    points = [];
  poly.forEach(([x, y], i) => {
    let A = poly[(i + poly.length - 1) % poly.length],
      B = poly[(i + 1) % poly.length];
    const step = ([nx, ny]) => {
      let rad = Array.isArray(amount) ? amount[i] : amount,
        k = Math.min(0.49, rad / Math.hypot(nx - x, ny - y));
      return [x + (nx - x) * k, y + (ny - y) * k];
    };
    points.push([step(A), [x, y], step(B)]);
  });
  shape.moveTo(...points[0][0]);
  for (let [a, b, c] of points) {
    shape.lineTo(...a);
    shape.quadraticCurveTo(...b, ...c);
  }
  shape.closePath();
  return shape;
}
function addShine(gr, x, y, z, width, height, amount = 0.42) {
  let canvas = document.createElement("canvas");
  canvas.width = canvas.height = 128;
  let ctx = canvas.getContext("2d"),
    g = ctx.createRadialGradient(64, 64, 4, 64, 64, 64);
  g.addColorStop(0, "rgba(9,13,48,1)");
  g.addColorStop(0.6, "rgba(16,12,38,.55)");
  g.addColorStop(1, "rgba(15,0,34,0)");
  ctx.fillStyle = g;
  ctx.fillRect(0, 0, 128, 128);
  let s = new T.Mesh(
    new T.PlaneGeometry(width, height),
    new T.MeshBasicMaterial({
      transparent: true,
      map: new T.CanvasTexture(canvas),
      opacity: amount,
      depthWrite: false,
    }),
  );
  s.position.set(x, y, z);
  gr.add(s);
  return s;
}
function cloud() {
  const gr = new T.Group(),
    s = new T.Shape();
  s.moveTo(-0.61, -0.47);
  s.bezierCurveTo(-1.01, -0.47, -1.06, 0.17, -0.53, 0.22);
  s.bezierCurveTo(-0.38, 0.75, 0.38, 0.78, 0.46, 0.28);
  s.bezierCurveTo(0.96, 0.29, 1.09, -0.47, 0.59, -0.47);
  s.closePath();
  const b = block(gr, "royal", s, 0, 0, 0, 0.54, 0.211);
  const bead = ball(gr, "sky", 0.52, -0.149, 0.33, 0.331);
  addShine(gr, 0.55, -0.22, 0.271, 0.98, 0.83, 0.57);
  gr.userData.bead = bead;
  return gr;
}
function layers() {
  let gr = new T.Group(),
    slabs = [];
  let top = block(
    gr,
    "leaf",
    rounded(
      [
        [-0.91, 0],
        [0, -0.61],
        [0.91, 0],
        [0, 0.61],
      ],
      0.19,
    ),
    0,
    0.52,
    0.04,
    0.42,
    0.146,
  );
  const v = rounded(
    [
      [-0.84, 0.26],
      [-0.84, 0.15],
      [0, -0.47],
      [0.84, 0.15],
      [0.84, 0.26],
      [0, -0.27],
    ],
    [0.04, 0.04, 0.15, 0.04, 0.04, 0.15],
  );
  for (const y of [-0.02, -0.47]) {
    let obj = block(gr, "blue", v, 0, y, -0.084, 0.29, 0.098);
    slabs.push(obj);
  }
  gr.userData.top = top;
  gr.userData.tiles = slabs;
  return gr;
}
function agency() {
  let g = new T.Group(),
    r = 0.732,
    t = 0.289;
  let arc = new T.Mesh(
    new T.TorusGeometry(r, t, 42, 98, 1.63 * PI),
    mat("iris"),
  );
  arc.rotation.z = PI * 0.4;
  g.add(arc);
  for (let ang of [PI * 0.4, PI * 0.03])
    ball(g, "iris", r * Math.cos(ang), r * Math.sin(ang), 0, t * 0.997);
  let b = ball(g, "amber", 0.62, 0.524, 0.29, 0.364);
  g.userData.bead = b;
  return g;
}
function note() {
  let g = new T.Group();
  block(
    g,
    "ice",
    rounded(
      [
        [-0.708, 0.918],
        [-0.708, -0.918],
        [0.708, -0.918],
        [0.708, 0.44],
        [0.197, 0.918],
      ],
      [0.17, 0.176, 0.17, 0.035, 0.035],
    ),
    0,
    0,
    0,
    0.365,
    0.138,
  );
  block(
    g,
    "amber",
    rounded(
      [
        [-0.24, 0.285],
        [-0.24, -0.245],
        [0.272, -0.245],
      ],
      [0.1, 0.1, 0.1],
    ),
    0.506,
    0.731,
    0.19,
    0.221,
    0.074,
  );
  for (let [k, y, l] of [
    [0, 0.006, 0.954],
    [1, -0.36, 0.73],
  ]) {
    addShine(g, k ? -0.13 : -0.02, y - 0.079, 0.184, l * 1.28, 0.305, 0.63);
    const e = rod(g, "snow", k ? -0.13 : -0.02, y, 0.208, l, 0.09, 0);
    e.scale.z = 0.88;
  }
  return g;
}
function timetable() {
  let g = new T.Group();
  block(
    g,
    "pearl",
    rounded(
      [
        [-0.86, 0.66],
        [-0.86, -0.67],
        [0.86, -0.67],
        [0.86, 0.66],
      ],
      0.113,
    ),
    0,
    -0.115,
    0,
    0.29,
    0.085,
  );
  block(
    g,
    "sky",
    rounded(
      [
        [-0.86, 0.21],
        [-0.86, -0.21],
        [0.86, -0.21],
        [0.86, 0.21],
      ],
      0.089,
    ),
    0,
    0.494,
    0.03,
    0.28,
    0.083,
  );
  for (const x of [-0.471, 0.471]) {
    rod(g, "aqua", x, 0.753, 0.195, 0.477, 0.109, 1.56);
    addShine(g, x, 0.557, 0.172, 0.38, 0.28, 0.46);
  }
  for (const [x, y, len] of [
    [-0.09, 0.246, 1.94],
    [0.065, -0.267, 1.95],
  ]) {
    addShine(g, x, y - 0.085, 0.154, len * 1.04, 0.39, 0.47);
    rod(g, "aqua", x, y, 0.201, len, 0.153);
  }
  const spike = rod(g, "amber", 0.001, 0.014, 0.414, 1.973, 0.141, PI / 2);
  g.userData.spike = spike;
  return g;
}
export function initStudio(canvas, context) {
  const renderer = new T.WebGLRenderer({
    context,
    canvas,
    alpha: true,
    antialias: true,
    powerPreference: "low-power",
    preserveDrawingBuffer: false,
  });
  const scene = new T.Scene(),
    cam = new T.OrthographicCamera(-1, 1, 1, -1, 0.1, 4500);
  cam.position.z = 1700;
  const models = [cloud(), layers(), agency(), note(), timetable()];
  scene.add(...models);
  let ch;
  function fit(w, h, dpr) {
    ch = h;
    cam.left = 0;
    cam.right = w;
    cam.bottom = 0;
    cam.top = h;
    cam.updateProjectionMatrix();
    renderer.setPixelRatio(dpr);
    renderer.setSize(w, h, false);
  }
  function draw(poses) {
    poses.forEach(({ x, y, size, rx, ry, rz, hot = 0, phase = 0 }, i) => {
      let model = models[i];
      model.rotation.set(rx, ry, rz, "ZXY");
      model.position.set(x, ch - y, 0);
      model.scale.setScalar(size / 2);
      const { bead, tiles, top, spike } = model.userData;
      if (tiles) {
        top.position.y = 0.634 + 0.083 * phase + 0.2 * hot;
        tiles[1].position.y = -0.586 - 0.046 * phase - 0.16 * hot;
      }
      if (i === 2) {
        bead.position.set(
          0.622 + 0.19 * hot + 0.03 * phase,
          0.52 + 0.17 * hot,
          0.26 + 0.09 * phase,
        );
      }
      if (i === 0) {
        bead.position.set(0.53, -0.135 + 0.042 * phase, 0.34 + hot * 0.19);
      }
      if (spike) {
        spike.position.x = 0.08 * phase + 0.24 * hot;
        spike.position.z = 0.402 + hot * 0.065;
      }
    });
    renderer.render(scene, cam);
  }
  return { draw, fit };
}
