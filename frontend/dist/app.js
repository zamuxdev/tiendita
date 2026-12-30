'use strict';
/* Tiendita — interfaz. JavaScript simple, sin dependencias.
   Toda la lógica de negocio vive en Go; aquí solo se pinta y se llama a la API.
   El dinero viaja siempre en centavos (enteros). */

// ---------- Utilidades ----------

/** Llama a los métodos de Go: api.BuscarProductos('coca') → Promise */
const api = new Proxy({}, { get: (_, metodo) => (...args) => window.go.app.App[metodo](...args) });

const $ = (sel, raiz = document) => raiz.querySelector(sel);
const $$ = (sel, raiz = document) => [...raiz.querySelectorAll(sel)];
const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

const formatoDinero = new Intl.NumberFormat('es-MX', { style: 'currency', currency: 'MXN' });
const pesos = (centavos) => formatoDinero.format((centavos || 0) / 100);
const importe = (precio, cantidad) => Math.round(precio * cantidad);

/** "1,234.50" o "$20" → centavos. Vacío o inválido → null */
function aCentavos(texto) {
  const limpio = String(texto ?? '').replace(/[$,\s]/g, '');
  if (limpio === '') return null;
  const n = Number(limpio);
  return Number.isFinite(n) ? Math.round(n * 100) : null;
}
function aNumero(texto) {
  const limpio = String(texto ?? '').replace(/[,\s]/g, '');
  if (limpio === '') return null;
  const n = Number(limpio);
  return Number.isFinite(n) ? n : null;
}
const centavosATexto = (c) => (c ? (c / 100).toFixed(2) : '');
function cantidadTexto(c, granel) {
  const t = Number(c.toFixed(3)).toLocaleString('es-MX', { maximumFractionDigits: 3 });
  return granel ? `${t} kg` : t;
}

const aFecha = (s) => new Date(String(s).replace(' ', 'T'));
const hora = (s) => aFecha(s).toLocaleTimeString('es-MX', { hour: 'numeric', minute: '2-digit' });
const fechaHora = (s) => aFecha(s).toLocaleString('es-MX', { weekday: 'short', day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' });
function isoLocal(d) {
  const p = (n) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

function avisar(texto, tipo = 'ok') {
  const el = document.createElement('div');
  el.className = `aviso aviso-${tipo}`;
  el.textContent = texto;
  $('#avisos').append(el);
  setTimeout(() => el.remove(), tipo === 'error' ? 6000 : 3000);
}
const fallo = (e) => avisar(String(e?.message ?? e), 'error');

// ---------- Estado ----------

const estado = {
  pantalla: 'vender',
  ticket: [],          // {clave, productoId, nombre, codigo, precio, cantidad, granel}
  resultados: [],
  indice: 0,
  textoResultados: '',
  ajustes: { nombreTienda: 'Mi tiendita', direccion: '', telefono: '', mensajeTicket: '' },
  ultimaVenta: null,
};

// ---------- Modales ----------

let modal = null;

/** Abre un modal que es un <form>: Enter en cualquier campo llama a alEnviar. */
/** soltarAlEscribir: si el usuario empieza a escribir o escanear, el modal se cierra
    y lo tecleado va al buscador (útil después de cobrar). */
function abrirModal({ titulo, cuerpo, acciones = '', ancho, alAbrir, alEnviar, alCerrar, soltarAlEscribir = false }) {
  cerrarModal(false);
  const capa = $('#capa-modal');
  capa.innerHTML = `
    <form class="modal" role="dialog" aria-modal="true" aria-labelledby="modal-titulo" novalidate
          ${ancho ? `style="width:min(${ancho}px,94vw)"` : ''}>
      <header><h2 id="modal-titulo">${esc(titulo)}</h2>
        <button type="button" class="cerrar" data-cerrar aria-label="Cerrar">×</button></header>
      <div class="modal-cuerpo">${cuerpo}</div>
      ${acciones ? `<footer>${acciones}</footer>` : ''}
    </form>`;
  capa.hidden = false;
  const form = $('form', capa);
  modal = { form, alCerrar, soltarAlEscribir };
  $$('[data-cerrar]', form).forEach((b) => (b.onclick = () => cerrarModal()));

  let enviando = false;
  form.onsubmit = async (e) => {
    e.preventDefault();
    if (enviando || !alEnviar) return;
    enviando = true;
    const botones = $$('button[type=submit]', form);
    botones.forEach((b) => (b.disabled = true));
    try {
      await alEnviar(form);
    } catch (err) {
      fallo(err);
    } finally {
      enviando = false;
      botones.forEach((b) => (b.disabled = false));
    }
  };
  alAbrir?.(form);
  const foco = $('[autofocus]', form) || $('input:not([type=hidden]):not([type=radio]), button[type=submit]', form);
  if (foco) { foco.focus(); foco.select?.(); }
  return form;
}

function cerrarModal(reenfocar = true) {
  if (!modal) return;
  const m = modal;
  modal = null;
  const capa = $('#capa-modal');
  capa.hidden = true;
  capa.innerHTML = '';
  m.alCerrar?.();
  if (reenfocar) enfocarPantalla();
}

function campo(form, nombre) { return form.elements[nombre]; }

// ---------- Navegación ----------

const pantallas = {};

function irA(nombre) {
  if (!pantallas[nombre]) return;
  cerrarModal(false);
  estado.pantalla = nombre;
  $$('.pantalla').forEach((p) => (p.hidden = p.id !== `p-${nombre}`));
  $$('.nav').forEach((b) => b.dataset.pantalla === nombre ? b.setAttribute('aria-current', 'page') : b.removeAttribute('aria-current'));
  pantallas[nombre].mostrar?.();
  enfocarPantalla();
}

function enfocarPantalla() {
  if (estado.pantalla === 'vender') $('#buscar').focus();
}

// =====================================================================
// VENDER
// =====================================================================

const buscar = $('#buscar');
const listaResultados = $('#resultados');
let temporizadorBusqueda;
let numeroBusqueda = 0;

/** "3*7501055" → {cantidad: 3, texto: "7501055"} */
function leerEntrada(valor) {
  const m = valor.match(/^\s*(\d+(?:\.\d+)?)\s*\*\s*(.*)$/);
  return m ? { cantidad: Number(m[1]), texto: m[2].trim() } : { cantidad: null, texto: valor.trim() };
}

buscar.addEventListener('input', () => {
  clearTimeout(temporizadorBusqueda);
  const { texto } = leerEntrada(buscar.value);
  if (!texto) return ocultarResultados();
  temporizadorBusqueda = setTimeout(() => buscarProductos(texto), 120);
});

async function buscarProductos(texto) {
  const n = ++numeroBusqueda;
  try {
    const r = await api.BuscarProductos(texto);
    if (n !== numeroBusqueda) return; // llegó una búsqueda más nueva
    mostrarResultados(r.slice(0, 8), texto);
  } catch (e) { fallo(e); }
}

function mostrarResultados(lista, texto) {
  estado.resultados = lista;
  estado.indice = 0;
  estado.textoResultados = texto;
  if (!lista.length) {
    listaResultados.innerHTML = `<li class="r-vacio">No hay productos que coincidan con «${esc(texto)}». Presiona Enter para registrarlo.</li>`;
  } else {
    listaResultados.innerHTML = lista.map((p, i) => `
      <li role="option" id="res-${i}" data-i="${i}" aria-selected="${i === 0}">
        <span class="r-nombre">${esc(p.nombre)}</span>
        <span class="r-precio">${pesos(p.precio)}${p.granel ? '<small> /kg</small>' : ''}</span>
        <span class="r-sub">${p.codigo ? esc(p.codigo) + ' · ' : ''}Quedan ${cantidadTexto(p.existencia, p.granel)}</span>
      </li>`).join('');
  }
  listaResultados.hidden = false;
  buscar.setAttribute('aria-expanded', 'true');
  buscar.setAttribute('aria-activedescendant', lista.length ? 'res-0' : '');
}

function moverSeleccion(delta) {
  if (listaResultados.hidden || !estado.resultados.length) return;
  estado.indice = (estado.indice + delta + estado.resultados.length) % estado.resultados.length;
  $$('li[role=option]', listaResultados).forEach((li, i) => li.setAttribute('aria-selected', i === estado.indice));
  const activo = $(`#res-${estado.indice}`);
  activo?.scrollIntoView({ block: 'nearest' });
  buscar.setAttribute('aria-activedescendant', `res-${estado.indice}`);
}

function ocultarResultados() {
  numeroBusqueda++;
  estado.resultados = [];
  estado.textoResultados = '';
  listaResultados.hidden = true;
  listaResultados.innerHTML = '';
  buscar.setAttribute('aria-expanded', 'false');
  buscar.removeAttribute('aria-activedescendant');
}

function limpiarBuscador() {
  clearTimeout(temporizadorBusqueda);
  buscar.value = '';
  ocultarResultados();
}

listaResultados.addEventListener('mousedown', (e) => {
  const li = e.target.closest('li[data-i]');
  if (!li) return;
  e.preventDefault();
  const { cantidad } = leerEntrada(buscar.value);
  const p = estado.resultados[Number(li.dataset.i)];
  limpiarBuscador();
  agregarAlTicket(p, cantidad);
});

/** Enter en el buscador: código exacto → producto seleccionado → buscar → ofrecer registrarlo. */
async function confirmarEntrada() {
  clearTimeout(temporizadorBusqueda);
  const { cantidad, texto } = leerEntrada(buscar.value);
  if (!texto) return;

  if (!listaResultados.hidden && estado.textoResultados === texto && estado.resultados.length) {
    const p = estado.resultados[estado.indice];
    limpiarBuscador();
    return agregarAlTicket(p, cantidad);
  }
  try {
    const p = await api.ProductoPorCodigo(texto);
    limpiarBuscador();
    return agregarAlTicket(p, cantidad);
  } catch { /* no es un código registrado: seguimos buscando por nombre */ }

  try {
    const r = await api.BuscarProductos(texto);
    if (r.length === 1) {
      limpiarBuscador();
      return agregarAlTicket(r[0], cantidad);
    }
    if (r.length > 1) return mostrarResultados(r.slice(0, 8), texto);
    limpiarBuscador();
    ofrecerRegistrar(texto, cantidad);
  } catch (e) { fallo(e); }
}

function ofrecerRegistrar(texto, cantidad) {
  const esCodigo = /^\d{4,}$/.test(texto);
  abrirModal({
    titulo: 'Producto no encontrado',
    cuerpo: `<p>No hay ningún producto ${esCodigo ? 'con el código' : 'llamado'} <strong>${esc(texto)}</strong>.</p>
             <p class="ayuda">Puedes registrarlo ahora y se agrega a esta venta, o cobrarlo como artículo sin registrar.</p>`,
    acciones: `<button type="button" class="btn btn-sutil" data-cerrar>Cancelar</button>
               <button type="button" class="btn" id="m-varios">Cobrar sin registrar</button>
               <button type="submit" class="btn btn-primario">Registrar producto</button>`,
    alAbrir: (f) => {
      $('#m-varios', f).onclick = () => abrirVarios();
      $('button[type=submit]', f).focus();
    },
    alEnviar: () => {
      abrirFormularioProducto(esCodigo ? { codigo: texto } : { nombre: texto }, (p) => agregarAlTicket(p, cantidad));
    },
  });
}

// ---- Ticket ----

function agregarAlTicket(p, cantidad = null) {
  if (p.granel && cantidad == null) return pedirPeso(p);
  const cant = cantidad ?? 1;
  let linea = !p.granel && estado.ticket.find((l) => l.productoId === p.id);
  if (linea) {
    linea.cantidad += cant;
  } else {
    linea = {
      clave: `p${p.id}-${Date.now()}`,
      productoId: p.id, nombre: p.nombre, codigo: p.codigo,
      precio: p.precio, cantidad: cant, granel: p.granel,
    };
    estado.ticket.push(linea);
  }
  pintarTicket(linea.clave);
}

function pedirPeso(p) {
  abrirModal({
    titulo: `¿Cuánto ${p.nombre}?`,
    cuerpo: `
      <p>${pesos(p.precio)} el kilo</p>
      <div class="dos">
        <label>Kilos<input name="kg" inputmode="decimal" autofocus placeholder="0.250"></label>
        <label>o en pesos<input name="pesos" inputmode="decimal" placeholder="$0.00"></label>
      </div>
      <div class="billetes">
        <button type="button" class="btn btn-chico" data-kg="0.25">¼ kg</button>
        <button type="button" class="btn btn-chico" data-kg="0.5">½ kg</button>
        <button type="button" class="btn btn-chico" data-kg="0.75">¾ kg</button>
        <button type="button" class="btn btn-chico" data-kg="1">1 kg</button>
      </div>`,
    acciones: `<button type="button" class="btn btn-sutil" data-cerrar>Cancelar</button>
               <button type="submit" class="btn btn-primario">Agregar</button>`,
    alAbrir: (f) => {
      const kg = campo(f, 'kg'), dinero = campo(f, 'pesos');
      kg.oninput = () => {
        const n = aNumero(kg.value);
        dinero.value = n ? (importe(p.precio, n) / 100).toFixed(2) : '';
      };
      dinero.oninput = () => {
        const c = aCentavos(dinero.value);
        kg.value = c ? String(Number((c / p.precio).toFixed(4))) : '';
      };
      $$('[data-kg]', f).forEach((b) => (b.onclick = () => {
        kg.value = b.dataset.kg; kg.oninput(); f.requestSubmit();
      }));
    },
    alEnviar: (f) => {
      let n = aNumero(campo(f, 'kg').value);
      const c = aCentavos(campo(f, 'pesos').value);
      if (!n && c) n = Number((c / p.precio).toFixed(4));
      if (!n || n <= 0) throw 'Escribe cuántos kilos o cuántos pesos.';
      cerrarModal();
      agregarAlTicket(p, n);
    },
  });
}

function abrirVarios() {
  abrirModal({
    titulo: 'Artículo sin registrar',
    cuerpo: `
      <label>Descripción<input name="nombre" value="Varios" maxlength="60"></label>
      <div class="dos">
        <label>Precio<input name="precio" inputmode="decimal" autofocus placeholder="$0.00"></label>
        <label>Cantidad<input name="cantidad" inputmode="decimal" value="1"></label>
      </div>`,
    acciones: `<button type="button" class="btn btn-sutil" data-cerrar>Cancelar</button>
               <button type="submit" class="btn btn-primario">Agregar</button>`,
    alEnviar: (f) => {
      const precio = aCentavos(campo(f, 'precio').value);
      const cantidad = aNumero(campo(f, 'cantidad').value);
      if (!precio || precio <= 0) throw 'Escribe el precio.';
      if (!cantidad || cantidad <= 0) throw 'La cantidad debe ser mayor a cero.';
      estado.ticket.push({
        clave: `v${Date.now()}`, productoId: 0, nombre: campo(f, 'nombre').value.trim() || 'Varios',
        codigo: '', precio, cantidad, granel: false,
      });
      cerrarModal();
      pintarTicket(estado.ticket.at(-1).clave);
    },
  });
}

const totalTicket = () => estado.ticket.reduce((s, l) => s + importe(l.precio, l.cantidad), 0);

function pintarTicket(resaltar) {
  const cuerpo = $('#lineas');
  cuerpo.innerHTML = estado.ticket.map((l) => `
    <tr data-clave="${l.clave}" class="${l.clave === resaltar ? 'recien' : ''}">
      <td><div class="l-nombre">${esc(l.nombre)}</div>${l.codigo ? `<div class="sub">${esc(l.codigo)}</div>` : ''}</td>
      <td class="num">${pesos(l.precio)}${l.granel ? '<span class="sub"> /kg</span>' : ''}</td>
      <td class="centro">
        <div class="cantidad">
          ${l.granel ? '' : `<button type="button" data-accion="menos" aria-label="Uno menos">−</button>`}
          <input value="${Number(l.cantidad.toFixed(4))}" inputmode="decimal" aria-label="Cantidad de ${esc(l.nombre)}">
          ${l.granel ? '<span class="unidad">kg</span>' : `<button type="button" data-accion="mas" aria-label="Uno más">+</button>`}
        </div>
      </td>
      <td class="num importe">${pesos(importe(l.precio, l.cantidad))}</td>
      <td><button type="button" class="quitar" data-accion="quitar" aria-label="Quitar ${esc(l.nombre)}">×</button></td>
    </tr>`).join('');
  $('#ticket-vacio').hidden = estado.ticket.length > 0;

  const total = totalTicket();
  $('#total').textContent = pesos(total);
  const piezas = estado.ticket.reduce((s, l) => s + (l.granel ? 1 : l.cantidad), 0);
  $('#num-articulos').textContent = estado.ticket.length
    ? `${Number(piezas.toFixed(3))} ${piezas === 1 ? 'artículo' : 'artículos'}`
    : 'Sin artículos';
  $('#btn-cobrar').disabled = !estado.ticket.length;
  if (resaltar) $(`tr[data-clave="${resaltar}"]`)?.scrollIntoView({ block: 'nearest' });
  localStorage.setItem('tiendita.ticket', JSON.stringify(estado.ticket));
}

$('#lineas').addEventListener('click', (e) => {
  const boton = e.target.closest('button[data-accion]');
  if (!boton) return;
  const clave = boton.closest('tr').dataset.clave;
  const i = estado.ticket.findIndex((l) => l.clave === clave);
  if (i < 0) return;
  const l = estado.ticket[i];
  if (boton.dataset.accion === 'mas') l.cantidad += 1;
  if (boton.dataset.accion === 'menos') l.cantidad = Math.max(1, l.cantidad - 1);
  if (boton.dataset.accion === 'quitar') estado.ticket.splice(i, 1);
  pintarTicket();
  enfocarPantalla();
});

$('#lineas').addEventListener('change', (e) => {
  if (e.target.tagName !== 'INPUT') return;
  const l = estado.ticket.find((x) => x.clave === e.target.closest('tr').dataset.clave);
  const n = aNumero(e.target.value);
  if (l && n && n > 0) l.cantidad = n;
  pintarTicket();
});
$('#lineas').addEventListener('keydown', (e) => {
  if (e.key === 'Enter' && e.target.tagName === 'INPUT') { e.target.blur(); enfocarPantalla(); }
});

$('#btn-varios').onclick = abrirVarios;
$('#btn-cobrar').onclick = cobrar;
$('#btn-vaciar').onclick = () => {
  if (!estado.ticket.length) return enfocarPantalla();
  abrirModal({
    titulo: 'Vaciar ticket',
    cuerpo: `<p>Se quitan los ${estado.ticket.length} productos de esta venta. No se registra nada.</p>`,
    acciones: `<button type="button" class="btn btn-sutil" data-cerrar>No, regresar</button>
               <button type="submit" class="btn btn-peligro">Vaciar ticket</button>`,
    alEnviar: () => { estado.ticket = []; pintarTicket(); cerrarModal(); },
  });
};

// ---- Cobrar ----

const BILLETES = [2000, 5000, 10000, 20000, 50000, 100000];

function cobrar() {
  if (!estado.ticket.length) return;
  const total = totalTicket();
  const sugerencias = BILLETES.filter((b) => b > total).slice(0, 3);
  abrirModal({
    titulo: 'Cobrar',
    ancho: 560,
    cuerpo: `
      <div class="resumen-cobro"><span>Total a cobrar</span><span class="cifra-grande">${pesos(total)}</span></div>
      <div class="segmentado" role="radiogroup" aria-label="Forma de pago">
        <label><input type="radio" name="metodo" value="efectivo" checked> Efectivo</label>
        <label><input type="radio" name="metodo" value="tarjeta"> Tarjeta</label>
        <label><input type="radio" name="metodo" value="transferencia"> Transferencia</label>
      </div>
      <div id="m-efectivo" class="formulario">
        <label>Paga con<input name="pago" inputmode="decimal" autofocus placeholder="${(total / 100).toFixed(2)}"></label>
        <div class="billetes">
          <button type="button" class="btn btn-chico" data-pago="${total}">Exacto</button>
          ${sugerencias.map((b) => `<button type="button" class="btn btn-chico" data-pago="${b}">${pesos(b).replace('.00', '')}</button>`).join('')}
        </div>
        <div class="cambio" id="m-cambio"><span>Cambio</span><span class="cifra-media">$0.00</span></div>
      </div>
      <p class="ayuda">Si te pagan exacto, solo presiona Enter.</p>`,
    acciones: `<button type="button" class="btn btn-sutil" data-cerrar>Regresar</button>
               <button type="submit" class="btn btn-primario">Cobrar ${pesos(total)}</button>`,
    alAbrir: (f) => {
      const pago = campo(f, 'pago');
      const caja = $('#m-cambio', f);
      const actualizar = () => {
        const c = aCentavos(pago.value) ?? total;
        const dif = c - total;
        caja.className = 'cambio ' + (dif < 0 ? 'falta' : 'ok');
        caja.innerHTML = dif < 0
          ? `<span>Faltan</span><span class="cifra-media">${pesos(-dif)}</span>`
          : `<span>Cambio</span><span class="cifra-media">${pesos(dif)}</span>`;
      };
      pago.oninput = actualizar;
      actualizar();
      $$('[data-pago]', f).forEach((b) => (b.onclick = () => {
        pago.value = (Number(b.dataset.pago) / 100).toFixed(2);
        actualizar();
        f.requestSubmit();
      }));
      $$('input[name=metodo]', f).forEach((r) => (r.onchange = () => {
        const efectivo = f.elements.metodo.value === 'efectivo';
        $('#m-efectivo', f).hidden = !efectivo;
        if (efectivo) pago.focus();
      }));
    },
    alEnviar: async (f) => {
      const metodo = f.elements.metodo.value;
      const pago = metodo === 'efectivo' ? (aCentavos(campo(f, 'pago').value) ?? total) : total;
      if (metodo === 'efectivo' && pago < total) throw `Faltan ${pesos(total - pago)}.`;
      const venta = await api.RegistrarVenta({
        metodo, pago,
        items: estado.ticket.map((l) => ({ productoId: l.productoId, cantidad: l.cantidad, nombre: l.nombre, precio: l.precio })),
      });
      estado.ticket = [];
      estado.ultimaVenta = venta;
      pintarTicket();
      pintarUltimaVenta();
      actualizarContadorPoca();
      mostrarVentaLista(venta);
    },
  });
}

function mostrarVentaLista(v) {
  abrirModal({
    titulo: 'Venta registrada',
    cuerpo: v.metodo === 'efectivo'
      ? `<div class="cambio-final"><div>Cambio</div><div class="cifra-grande">${pesos(v.cambio)}</div>
           <p>Pagó con ${pesos(v.pago)} · Total ${pesos(v.total)}</p></div>`
      : `<div class="cambio-final"><div>Pagado con ${v.metodo}</div><div class="cifra-grande">${pesos(v.total)}</div></div>`,
    acciones: `<button type="button" class="btn" id="m-imprimir">Imprimir ticket</button>
               <button type="submit" class="btn btn-primario" autofocus>Nueva venta</button>`,
    alAbrir: (f) => ($('#m-imprimir', f).onclick = () => imprimirTicket(v)),
    alEnviar: () => cerrarModal(),
    soltarAlEscribir: true,
  });
}

function pintarUltimaVenta() {
  const v = estado.ultimaVenta;
  const el = $('#ultima-venta');
  el.hidden = !v;
  if (!v) return;
  el.innerHTML = `Última venta, ${hora(v.fecha)}<br>
    <strong>${pesos(v.total)}</strong> ${v.metodo === 'efectivo' ? `· cambio ${pesos(v.cambio)}` : `con ${v.metodo}`}<br>
    <button class="btn-texto" id="reimprimir">Imprimir su ticket</button>`;
  $('#reimprimir').onclick = () => imprimirTicket(v);
}

pantallas.vender = { mostrar() {} };

// =====================================================================
// PRODUCTOS
// =====================================================================

const entradaProductos = $('#buscar-productos');
let temporizadorProductos;

pantallas.productos = {
  mostrar() { cargarProductos(); },
};

entradaProductos.addEventListener('input', () => {
  clearTimeout(temporizadorProductos);
  temporizadorProductos = setTimeout(cargarProductos, 150);
});
$('#solo-poca').addEventListener('change', cargarProductos);
$('#btn-nuevo-producto').onclick = () => abrirFormularioProducto({}, () => cargarProductos());

let productosVisibles = [];

async function cargarProductos() {
  try {
    const soloPoca = $('#solo-poca').checked;
    let lista = soloPoca ? await api.PocaExistencia() : await api.BuscarProductos(entradaProductos.value);
    if (soloPoca && entradaProductos.value.trim()) {
      const q = entradaProductos.value.trim().toLowerCase();
      lista = lista.filter((p) => p.nombre.toLowerCase().includes(q) || p.codigo === q);
    }
    productosVisibles = lista;
    pintarProductos(lista);
  } catch (e) { fallo(e); }
}

function pintarProductos(lista) {
  $('#tabla-productos').innerHTML = lista.map((p) => {
    const ganancia = p.costo > 0 ? p.precio - p.costo : null;
    const poca = p.minimo > 0 && p.existencia <= p.minimo;
    return `
      <tr data-id="${p.id}">
        <td><div>${esc(p.nombre)}</div><div class="sub">${p.codigo ? esc(p.codigo) : 'Sin código'}${p.granel ? ' · por kilo' : ''}</div></td>
        <td class="num">${pesos(p.precio)}</td>
        <td class="num">${p.costo ? pesos(p.costo) : '<span class="sub">—</span>'}</td>
        <td class="num">${ganancia == null ? '<span class="sub">—</span>'
          : `${pesos(ganancia)} <span class="sub">${Math.round((ganancia / p.precio) * 100)}%</span>`}</td>
        <td class="num">${poca || p.existencia < 0
          ? `<span class="etiqueta etiqueta-alerta">${cantidadTexto(p.existencia, p.granel)}</span>`
          : cantidadTexto(p.existencia, p.granel)}</td>
        <td class="acciones-fila">
          <button class="btn-texto" data-accion="surtir">Surtir</button>
          <button class="btn-texto" data-accion="editar">Editar</button>
          <button class="btn-texto peligro" data-accion="eliminar">Eliminar</button>
        </td>
      </tr>`;
  }).join('');

  const vacio = $('#productos-vacio');
  vacio.hidden = lista.length > 0;
  if (!lista.length) {
    vacio.innerHTML = $('#solo-poca').checked
      ? '<p class="vacio-titulo">Nada se está acabando.</p><p>Aquí aparecen los productos que llegan a su mínimo.</p>'
      : entradaProductos.value.trim()
        ? `<p class="vacio-titulo">Ningún producto coincide con «${esc(entradaProductos.value.trim())}».</p>`
        : `<p class="vacio-titulo">Todavía no hay productos.</p>
           <p>Registra lo que vendes con su precio. Si tienes lector de códigos, escanea cada producto al registrarlo.</p>
           <button class="btn btn-primario" id="vacio-nuevo">Registrar el primero</button>`;
    $('#vacio-nuevo')?.addEventListener('click', () => abrirFormularioProducto({}, () => cargarProductos()));
  }
}

$('#tabla-productos').addEventListener('click', (e) => {
  const boton = e.target.closest('button[data-accion]');
  if (!boton) return;
  const p = productosVisibles.find((x) => x.id === Number(boton.closest('tr').dataset.id));
  if (!p) return;
  if (boton.dataset.accion === 'editar') abrirFormularioProducto(p, () => cargarProductos());
  if (boton.dataset.accion === 'surtir') abrirSurtir(p);
  if (boton.dataset.accion === 'eliminar') confirmarEliminar(p);
});

function abrirFormularioProducto(p, alGuardar) {
  const nuevo = !p.id;
  abrirModal({
    titulo: nuevo ? 'Nuevo producto' : 'Editar producto',
    ancho: 600,
    cuerpo: `
      <label>Nombre<input name="nombre" value="${esc(p.nombre)}" maxlength="80" placeholder="Coca-Cola 600 ml" ${p.nombre ? '' : 'autofocus'}></label>
      <label>Código de barras<input name="codigo" value="${esc(p.codigo)}" maxlength="40" placeholder="Escanéalo aquí (opcional)"></label>
      <div class="dos">
        <label>Precio de venta<input name="precio" inputmode="decimal" value="${centavosATexto(p.precio)}" placeholder="$0.00" ${p.nombre ? 'autofocus' : ''}></label>
        <label>Lo que te cuesta<input name="costo" inputmode="decimal" value="${centavosATexto(p.costo)}" placeholder="$0.00 (opcional)"></label>
      </div>
      <p class="ayuda" id="m-margen">Con el costo puedes ver cuánto ganas.</p>
      <div class="dos">
        <label>Existencia<input name="existencia" inputmode="decimal" value="${p.existencia ?? ''}" placeholder="0"></label>
        <label>Avisarme cuando queden<input name="minimo" inputmode="decimal" value="${p.minimo || ''}" placeholder="0 (no avisar)"></label>
      </div>
      <label class="casilla"><input type="checkbox" name="granel" ${p.granel ? 'checked' : ''}> Se vende por kilo (a granel)</label>`,
    acciones: `<button type="button" class="btn btn-sutil" data-cerrar>Cancelar</button>
               <button type="submit" class="btn btn-primario">${nuevo ? 'Registrar producto' : 'Guardar cambios'}</button>`,
    alAbrir: (f) => {
      const margen = () => {
        const precio = aCentavos(campo(f, 'precio').value), costo = aCentavos(campo(f, 'costo').value);
        const unidad = campo(f, 'granel').checked ? 'kilo' : 'pieza';
        $('#m-margen', f).textContent = precio > 0 && costo > 0
          ? `Ganas ${pesos(precio - costo)} por ${unidad} (${Math.round(((precio - costo) / precio) * 100)}%).`
          : 'Con el costo puedes ver cuánto ganas.';
      };
      ['precio', 'costo', 'granel'].forEach((n) => campo(f, n).addEventListener('input', margen));
      margen();
      // Los lectores de código mandan Enter al final: que no guarde a medias.
      campo(f, 'codigo').addEventListener('keydown', (e) => {
        if (e.key === 'Enter') { e.preventDefault(); campo(f, 'precio').focus(); }
      });
    },
    alEnviar: async (f) => {
      const precio = aCentavos(campo(f, 'precio').value);
      if (precio == null || precio <= 0) throw 'Escribe el precio de venta.';
      const guardado = await api.GuardarProducto({
        id: p.id || 0,
        nombre: campo(f, 'nombre').value,
        codigo: campo(f, 'codigo').value,
        precio,
        costo: aCentavos(campo(f, 'costo').value) ?? 0,
        existencia: aNumero(campo(f, 'existencia').value) ?? 0,
        minimo: aNumero(campo(f, 'minimo').value) ?? 0,
        granel: campo(f, 'granel').checked,
      });
      cerrarModal();
      avisar(nuevo ? `${guardado.nombre} registrado` : 'Cambios guardados');
      actualizarContadorPoca();
      alGuardar?.(guardado);
    },
  });
}

function abrirSurtir(p) {
  const unidad = p.granel ? 'kilo' : 'pieza';
  abrirModal({
    titulo: `Surtir ${p.nombre}`,
    cuerpo: `
      <p>Hay ${cantidadTexto(p.existencia, p.granel)}.</p>
      <div class="dos">
        <label>${p.granel ? 'Kilos que llegaron' : 'Piezas que llegaron'}<input name="cantidad" inputmode="decimal" autofocus></label>
        <label>Costo por ${unidad}<input name="costo" inputmode="decimal" value="${centavosATexto(p.costo)}" placeholder="$0.00"></label>
      </div>
      <p class="ayuda" id="m-queda"></p>`,
    acciones: `<button type="button" class="btn btn-sutil" data-cerrar>Cancelar</button>
               <button type="submit" class="btn btn-primario">Surtir</button>`,
    alAbrir: (f) => {
      campo(f, 'cantidad').oninput = () => {
        const n = aNumero(campo(f, 'cantidad').value);
        $('#m-queda', f).textContent = n > 0 ? `Quedarán ${cantidadTexto(p.existencia + n, p.granel)}.` : '';
      };
    },
    alEnviar: async (f) => {
      const n = aNumero(campo(f, 'cantidad').value);
      if (!n || n <= 0) throw 'Escribe cuánto llegó.';
      const actualizado = await api.Surtir(p.id, n, aCentavos(campo(f, 'costo').value) ?? 0);
      cerrarModal();
      avisar(`${actualizado.nombre}: ahora hay ${cantidadTexto(actualizado.existencia, actualizado.granel)}`);
      actualizarContadorPoca();
      cargarProductos();
    },
  });
}

function confirmarEliminar(p) {
  abrirModal({
    titulo: `Eliminar ${p.nombre}`,
    cuerpo: `<p>Ya no aparecerá para vender. Las ventas que ya hiciste no cambian.</p>`,
    acciones: `<button type="button" class="btn btn-sutil" data-cerrar>Cancelar</button>
               <button type="submit" class="btn btn-peligro">Eliminar producto</button>`,
    alEnviar: async () => {
      await api.EliminarProducto(p.id);
      cerrarModal();
      avisar(`${p.nombre} eliminado`);
      actualizarContadorPoca();
      cargarProductos();
    },
  });
}

async function actualizarContadorPoca() {
  try {
    const n = (await api.PocaExistencia()).length;
    const el = $('#contador-poca');
    el.hidden = n === 0;
    el.textContent = n;
    el.title = `${n} ${n === 1 ? 'producto se está acabando' : 'productos se están acabando'}`;
  } catch { /* no es crítico */ }
}

// =====================================================================
// CAJA
// =====================================================================

pantallas.caja = { mostrar: cargarCaja };
let turno = null;

async function cargarCaja() {
  try {
    const [t, ventas, movs, cortes] = await Promise.all([
      api.TurnoActual(), api.VentasDelTurno(), api.MovimientosDelTurno(), api.CortesAnteriores(),
    ]);
    turno = t;
    pintarCuenta(t);
    pintarVentasTurno(ventas);
    pintarMovimientos(movs);
    pintarCortes(cortes);
  } catch (e) { fallo(e); }
}

function pintarCuenta(t) {
  $('#turno-desde').textContent = `Turno abierto desde el ${fechaHora(t.abiertoEn)}`;
  const vendido = t.ventasEfectivo + t.ventasTarjeta + t.ventasTransferencia;
  $('#cuenta').innerHTML = `
    <h2>Lo que debe haber en la caja</h2>
    <div class="cuenta-fila"><span>Fondo inicial <button class="btn-texto" id="cambiar-fondo">Cambiar</button></span><span class="monto">${pesos(t.fondo)}</span></div>
    <div class="cuenta-fila signo-mas"><span>Ventas en efectivo</span><span class="monto">${pesos(t.ventasEfectivo)}</span></div>
    <div class="cuenta-fila signo-mas"><span>Dinero que metiste</span><span class="monto">${pesos(t.entradas)}</span></div>
    <div class="cuenta-fila signo-menos"><span>Dinero que sacaste</span><span class="monto">${pesos(t.salidas)}</span></div>
    <div class="cuenta-total"><span>Debe haber</span><span class="cifra-grande">${pesos(t.esperado)}</span></div>
    <div class="cuenta-otros">
      Vendiste ${pesos(vendido)} en ${t.numVentas} ${t.numVentas === 1 ? 'venta' : 'ventas'}.
      ${textoNoEfectivo(t)}
    </div>`;
  $('#cambiar-fondo').onclick = () => abrirModal({
    titulo: 'Fondo inicial',
    cuerpo: `<label>¿Con cuánto cambio empezó la caja?<input name="fondo" inputmode="decimal" value="${centavosATexto(t.fondo)}"></label>`,
    acciones: `<button type="button" class="btn btn-sutil" data-cerrar>Cancelar</button>
               <button type="submit" class="btn btn-primario">Guardar fondo</button>`,
    alEnviar: async (f) => {
      const fondo = aCentavos(campo(f, 'fondo').value) ?? 0;
      await api.CambiarFondo(fondo);
      cerrarModal();
      cargarCaja();
    },
  });
}

function textoNoEfectivo(t) {
  const partes = [];
  if (t.ventasTarjeta) partes.push(`${pesos(t.ventasTarjeta)} fue con tarjeta`);
  if (t.ventasTransferencia) partes.push(`${pesos(t.ventasTransferencia)} por transferencia`);
  return partes.length ? `De eso, ${partes.join(' y ')}; ese dinero no está en la caja.` : '';
}

function resumenArticulos(items) {
  const nombres = items.map((i) => (i.cantidad !== 1 && !Number.isInteger(i.cantidad) ? `${cantidadTexto(i.cantidad, true)} ${i.nombre}` : i.cantidad > 1 ? `${i.cantidad} ${i.nombre}` : i.nombre));
  return nombres.length > 2 ? `${nombres.slice(0, 2).join(', ')} y ${nombres.length - 2} más` : nombres.join(', ');
}

let ventasTurno = [];
function pintarVentasTurno(ventas) {
  ventasTurno = ventas;
  $('#ventas-turno').innerHTML = ventas.length
    ? `<div class="lista">${ventas.map((v) => `
        <div class="lista-fila ${v.cancelada ? 'cancelada' : ''}" data-id="${v.id}">
          <span class="hora">${hora(v.fecha)}</span>
          <div class="detalle"><div>${esc(resumenArticulos(v.items))}</div>
            <div class="sub">${v.cancelada ? 'Cancelada' : v.metodo[0].toUpperCase() + v.metodo.slice(1)}</div></div>
          <span class="num">${pesos(v.total)}</span>
          <span class="acciones-fila">
            <button class="btn-texto" data-accion="ticket">Ticket</button>
            ${v.cancelada ? '' : '<button class="btn-texto peligro" data-accion="cancelar">Cancelar</button>'}
          </span>
        </div>`).join('')}</div>`
    : '<p class="lista-vacia">Todavía no hay ventas en este turno.</p>';
}

$('#ventas-turno').addEventListener('click', (e) => {
  const boton = e.target.closest('button[data-accion]');
  if (!boton) return;
  const v = ventasTurno.find((x) => x.id === Number(boton.closest('[data-id]').dataset.id));
  if (!v) return;
  if (boton.dataset.accion === 'ticket') imprimirTicket(v);
  if (boton.dataset.accion === 'cancelar') abrirModal({
    titulo: 'Cancelar venta',
    cuerpo: `<p>Venta de las ${hora(v.fecha)} por <strong>${pesos(v.total)}</strong>: ${esc(resumenArticulos(v.items))}.</p>
             <p class="ayuda">Los productos regresan al inventario y la venta deja de contar en el corte. ${v.metodo === 'efectivo' ? 'Devuelve el dinero al cliente.' : ''}</p>`,
    acciones: `<button type="button" class="btn btn-sutil" data-cerrar>No cancelar</button>
               <button type="submit" class="btn btn-peligro">Cancelar venta</button>`,
    alEnviar: async () => {
      await api.CancelarVenta(v.id);
      cerrarModal();
      avisar('Venta cancelada');
      actualizarContadorPoca();
      cargarCaja();
    },
  });
});

function pintarMovimientos(movs) {
  $('#movimientos').innerHTML = movs.length
    ? `<div class="lista">${movs.map((m) => `
        <div class="lista-fila">
          <span class="hora">${hora(m.fecha)}</span>
          <div class="detalle"><div>${esc(m.concepto)}</div></div>
          <span class="num ${m.tipo === 'salida' ? 'dif-menos' : 'dif-mas'}">${m.tipo === 'salida' ? '−' : '+'}${pesos(m.monto)}</span>
          <span></span>
        </div>`).join('')}</div>`
    : '<p class="lista-vacia">Aquí aparecen los pagos a proveedores, retiros y el cambio que agregues.</p>';
}

function pintarCortes(cortes) {
  $('#cortes').innerHTML = cortes.length
    ? `<table class="tabla"><thead><tr><th>Cerrado</th><th class="num">Vendido</th><th class="num">Debía haber</th><th class="num">Contaste</th><th class="num">Diferencia</th><th></th></tr></thead><tbody>
        ${cortes.map((c, i) => `<tr>
          <td>${fechaHora(c.cerradoEn)}</td>
          <td class="num">${pesos(c.ventasEfectivo + c.ventasTarjeta + c.ventasTransferencia)}</td>
          <td class="num">${pesos(c.esperado)}</td>
          <td class="num">${pesos(c.contado)}</td>
          <td class="num">${textoDiferencia(c.diferencia)}</td>
          <td class="acciones-fila"><button class="btn-texto" data-i="${i}">Imprimir</button></td>
        </tr>`).join('')}</tbody></table>`
    : '<p class="lista-vacia">Cuando hagas tu primer corte aparecerá aquí.</p>';
  $$('#cortes button[data-i]').forEach((b) => (b.onclick = () => imprimirCorte(cortes[Number(b.dataset.i)])));
}

function textoDiferencia(d) {
  if (d === 0) return 'Cuadró';
  return d > 0 ? `<span class="dif-mas">Sobraron ${pesos(d)}</span>` : `<span class="dif-menos">Faltaron ${pesos(-d)}</span>`;
}

$('#btn-entrada').onclick = () => abrirMovimiento('entrada');
$('#btn-salida').onclick = () => abrirMovimiento('salida');

function abrirMovimiento(tipo) {
  const salida = tipo === 'salida';
  const sugerencias = salida
    ? ['Pago a proveedor', 'Compra de mercancía', 'Retiro', 'Luz', 'Gas']
    : ['Cambio para la caja', 'Préstamo', 'Otro ingreso'];
  abrirModal({
    titulo: salida ? 'Sacar dinero de la caja' : 'Meter dinero a la caja',
    cuerpo: `
      <label>Cantidad<input name="monto" inputmode="decimal" autofocus placeholder="$0.00"></label>
      <label>${salida ? '¿Para qué?' : '¿De dónde viene?'}<input name="concepto" list="m-sugerencias" maxlength="80"></label>
      <datalist id="m-sugerencias">${sugerencias.map((s) => `<option value="${s}">`).join('')}</datalist>`,
    acciones: `<button type="button" class="btn btn-sutil" data-cerrar>Cancelar</button>
               <button type="submit" class="btn btn-primario">${salida ? 'Sacar dinero' : 'Meter dinero'}</button>`,
    alEnviar: async (f) => {
      const monto = aCentavos(campo(f, 'monto').value);
      if (!monto || monto <= 0) throw 'Escribe la cantidad.';
      await api.RegistrarMovimiento(tipo, monto, campo(f, 'concepto').value);
      cerrarModal();
      avisar(salida ? `Sacaste ${pesos(monto)}` : `Metiste ${pesos(monto)}`);
      cargarCaja();
    },
  });
}

$('#btn-corte').onclick = async () => {
  try { turno = await api.TurnoActual(); } catch (e) { return fallo(e); }
  const t = turno;
  abrirModal({
    titulo: 'Corte de caja',
    cuerpo: `
      <div class="resumen-cobro"><span>Debe haber en la caja</span><span class="cifra-media">${pesos(t.esperado)}</span></div>
      <label>¿Cuánto efectivo contaste?<input name="contado" inputmode="decimal" autofocus placeholder="$0.00"></label>
      <div class="cambio" id="m-dif"><span>Cuenta el dinero y escribe el total</span><span></span></div>
      <label>¿Cuánto dejas de cambio para el siguiente turno?<input name="fondo" inputmode="decimal" value="${centavosATexto(t.fondo)}"></label>
      <p class="ayuda" id="m-retiras"></p>
      <label>Notas<input name="notas" maxlength="120" placeholder="Opcional"></label>`,
    acciones: `<button type="button" class="btn btn-sutil" data-cerrar>Cancelar</button>
               <button type="submit" class="btn btn-primario">Cerrar turno</button>`,
    alAbrir: (f) => {
      const actualizar = () => {
        const contado = aCentavos(campo(f, 'contado').value);
        const fondo = aCentavos(campo(f, 'fondo').value) ?? 0;
        const caja = $('#m-dif', f);
        if (contado == null) {
          caja.className = 'cambio';
          caja.innerHTML = '<span>Cuenta el dinero y escribe el total</span><span></span>';
          $('#m-retiras', f).textContent = '';
          return;
        }
        const d = contado - t.esperado;
        caja.className = 'cambio ' + (d < 0 ? 'falta' : 'ok');
        caja.innerHTML = d === 0 ? '<span>Cuadra exacto</span><span class="cifra-media">$0.00</span>'
          : `<span>${d > 0 ? 'Sobran' : 'Faltan'}</span><span class="cifra-media">${pesos(Math.abs(d))}</span>`;
        $('#m-retiras', f).textContent = fondo <= contado ? `Te llevas ${pesos(contado - fondo)}.` : 'El cambio no puede ser mayor a lo que contaste.';
      };
      let fondoEditado = false;
      campo(f, 'contado').oninput = () => {
        // Mientras no lo cambien a mano, el fondo sugerido nunca pasa de lo contado.
        const contado = aCentavos(campo(f, 'contado').value);
        if (!fondoEditado && contado != null) campo(f, 'fondo').value = centavosATexto(Math.min(t.fondo, contado)) || '0.00';
        actualizar();
      };
      campo(f, 'fondo').oninput = () => { fondoEditado = true; actualizar(); };
    },
    alEnviar: async (f) => {
      const contado = aCentavos(campo(f, 'contado').value);
      if (contado == null) throw 'Escribe cuánto efectivo contaste.';
      const fondo = aCentavos(campo(f, 'fondo').value) ?? 0;
      const cerrado = await api.HacerCorte(contado, fondo, campo(f, 'notas').value);
      abrirModal({
        titulo: 'Corte hecho',
        cuerpo: `<div class="cambio-final"><div>${cerrado.diferencia === 0 ? 'La caja cuadró' : cerrado.diferencia > 0 ? 'Sobraron' : 'Faltaron'}</div>
                  ${cerrado.diferencia === 0 ? '' : `<div class="cifra-grande" style="color:${cerrado.diferencia > 0 ? 'var(--verde-oscuro)' : 'var(--chile)'}">${pesos(Math.abs(cerrado.diferencia))}</div>`}
                  <p>Empieza un turno nuevo con ${pesos(fondo)} de cambio.</p></div>`,
        acciones: `<button type="button" class="btn" id="m-imprimir">Imprimir corte</button>
                   <button type="submit" class="btn btn-primario" autofocus>Listo</button>`,
        alAbrir: (f2) => ($('#m-imprimir', f2).onclick = () => imprimirCorte(cerrado)),
        alEnviar: () => cerrarModal(),
      });
      cargarCaja();
    },
  });
};

// =====================================================================
// REPORTES
// =====================================================================

pantallas.reportes = {
  mostrar() { if (!$('#desde').value) elegirRango('7'); else cargarReporte(); },
};

function elegirRango(rango) {
  const hoy = new Date();
  let desde = new Date(hoy), hasta = new Date(hoy);
  if (rango === '7') desde.setDate(hoy.getDate() - 6);
  if (rango === 'mes') desde = new Date(hoy.getFullYear(), hoy.getMonth(), 1);
  if (rango === 'mes-pasado') {
    desde = new Date(hoy.getFullYear(), hoy.getMonth() - 1, 1);
    hasta = new Date(hoy.getFullYear(), hoy.getMonth(), 0);
  }
  $('#desde').value = isoLocal(desde);
  $('#hasta').value = isoLocal(hasta);
  marcarRango(rango);
  cargarReporte();
}
function marcarRango(rango) {
  $$('#rangos button').forEach((b) => b.setAttribute('aria-pressed', b.dataset.rango === rango));
}
$$('#rangos button').forEach((b) => (b.onclick = () => elegirRango(b.dataset.rango)));
['#desde', '#hasta'].forEach((s) => $(s).addEventListener('change', () => { marcarRango(null); cargarReporte(); }));

async function cargarReporte() {
  const desde = $('#desde').value, hasta = $('#hasta').value;
  if (!desde || !hasta) return;
  try {
    const [r, poca] = await Promise.all([api.GenerarReporte(desde, hasta), api.PocaExistencia()]);
    pintarCifras(r);
    pintarGrafica(r.porDia);
    pintarMasVendidos(r.masVendidos);
    pintarPorSurtir(poca);
  } catch (e) { fallo(e); }
}

function pintarCifras(r) {
  const cifra = (valor, que) => `<div class="cifra"><div class="valor">${valor}</div><div class="que">${que}</div></div>`;
  $('#cifras').innerHTML =
    cifra(pesos(r.total), 'Vendiste') +
    cifra(pesos(r.ganancia), 'Ganaste') +
    cifra(r.numVentas.toLocaleString('es-MX'), r.numVentas === 1 ? 'Venta' : 'Ventas') +
    cifra(pesos(r.ticketPromedio), 'Gasto promedio por cliente') +
    cifra(pesos(r.gastos), 'Sacaste de la caja');
  const nota = $('#nota-costo');
  nota.hidden = !r.sinCosto;
  nota.textContent = r.sinCosto
    ? `${pesos(r.sinCosto)} de lo vendido son productos sin costo registrado, así que la ganancia real es menor. Agrega el costo en Productos para que salga exacta.`
    : '';
}

function pintarGrafica(dias) {
  const cont = $('#grafica');
  if (dias.length < 2) {
    cont.innerHTML = `<div class="vacio"><p>Elige un periodo de varios días para ver la gráfica.</p></div>`;
    return;
  }
  if (!dias.some((d) => d.total > 0)) {
    cont.innerHTML = `<div class="vacio"><p class="vacio-titulo">No hubo ventas en estos días.</p></div>`;
    return;
  }
  const ancho = Math.max(cont.clientWidth, 300), alto = 240;
  const m = { izq: 64, der: 8, arriba: 10, abajo: 28 };
  const w = ancho - m.izq - m.der, h = alto - m.arriba - m.abajo;
  const paso = pasoBonito(Math.max(...dias.map((d) => d.total)) / 4);
  const marcas = Math.ceil(Math.max(...dias.map((d) => d.total)) / paso);
  const maximo = paso * marcas;
  const y = (v) => m.arriba + h - (v / maximo) * h;
  const banda = w / dias.length;
  const barra = Math.max(2, Math.min(44, banda - 2));
  const cadaCuanto = Math.ceil(34 / banda); // no amontonar etiquetas

  const lineas = Array.from({ length: marcas + 1 }, (_, i) => {
    const v = paso * i;
    return `<line x1="${m.izq}" x2="${ancho - m.der}" y1="${y(v)}" y2="${y(v)}"></line>
            <text x="${m.izq - 8}" y="${y(v) + 4}" text-anchor="end" class="eje-y">${pesosCortos(v)}</text>`;
  }).join('');

  const barras = dias.map((d, i) => {
    const x = m.izq + i * banda + (banda - barra) / 2;
    const alt = d.total > 0 ? Math.max(2, (d.total / maximo) * h) : 0;
    const r = Math.min(4, barra / 2, alt);
    const top = m.arriba + h - alt;
    const camino = alt > 0
      ? `M${x},${m.arriba + h} V${top + r} Q${x},${top} ${x + r},${top} H${x + barra - r} Q${x + barra},${top} ${x + barra},${top + r} V${m.arriba + h} Z`
      : '';
    const fecha = new Date(d.dia + 'T12:00:00');
    const etiqueta = i % cadaCuanto === 0
      ? `<text x="${m.izq + i * banda + banda / 2}" y="${alto - 8}" text-anchor="middle">${fecha.getDate()}</text>` : '';
    return `<rect class="zona" data-i="${i}" x="${m.izq + i * banda}" y="${m.arriba}" width="${banda}" height="${h}"></rect>
            ${camino ? `<path class="barra" d="${camino}"></path>` : ''}${etiqueta}`;
  }).join('');

  cont.innerHTML = `<svg viewBox="0 0 ${ancho} ${alto}" role="img" aria-label="Ventas por día del ${dias[0].dia} al ${dias.at(-1).dia}">
      <g class="rejilla eje">${lineas}</g>
      <g class="eje">${barras}</g>
      <line class="base" x1="${m.izq}" x2="${ancho - m.der}" y1="${m.arriba + h}" y2="${m.arriba + h}"></line>
    </svg>`;

  const tip = $('#tooltip');
  $$('.zona', cont).forEach((z) => {
    z.addEventListener('mousemove', (e) => {
      const d = dias[Number(z.dataset.i)];
      const fecha = new Date(d.dia + 'T12:00:00').toLocaleDateString('es-MX', { weekday: 'long', day: 'numeric', month: 'long' });
      tip.innerHTML = `${fecha}<strong>${pesos(d.total)}</strong>${d.numVentas} ${d.numVentas === 1 ? 'venta' : 'ventas'}`;
      tip.hidden = false;
      const x = Math.min(e.clientX + 14, window.innerWidth - tip.offsetWidth - 8);
      tip.style.left = `${x}px`;
      tip.style.top = `${e.clientY - tip.offsetHeight - 12}px`;
      z.nextElementSibling?.classList?.add('activa');
    });
    z.addEventListener('mouseleave', () => {
      tip.hidden = true;
      z.nextElementSibling?.classList?.remove('activa');
    });
  });
}

/** Redondea hacia arriba a 1, 2 o 5 × 10ⁿ para que el eje tenga números limpios. */
function pasoBonito(valor) {
  const base = Math.pow(10, Math.floor(Math.log10(valor)));
  for (const f of [1, 2, 5, 10]) if (f * base >= valor) return f * base;
  return 10 * base;
}
function pesosCortos(c) {
  const p = c / 100;
  if (p >= 1000) return `$${(p / 1000).toLocaleString('es-MX', { maximumFractionDigits: 1 })} mil`;
  return `$${p.toLocaleString('es-MX', { maximumFractionDigits: 0 })}`;
}

function pintarMasVendidos(lista) {
  $('#mas-vendidos').innerHTML = lista.length
    ? `<table class="tabla"><thead><tr><th>Producto</th><th class="num">Cantidad</th><th class="num">Vendido</th></tr></thead><tbody>
        ${lista.map((m) => `<tr><td>${esc(m.nombre)}</td><td class="num">${cantidadTexto(m.cantidad, !Number.isInteger(m.cantidad))}</td><td class="num">${pesos(m.total)}</td></tr>`).join('')}
      </tbody></table>`
    : '<p class="lista-vacia">Sin ventas en este periodo.</p>';
}

let listaPorSurtir = [];
function pintarPorSurtir(lista) {
  listaPorSurtir = lista;
  $('#btn-imprimir-surtir').hidden = !lista.length;
  $('#por-surtir').innerHTML = lista.length
    ? `<table class="tabla"><thead><tr><th>Producto</th><th class="num">Quedan</th><th class="num">Mínimo</th></tr></thead><tbody>
        ${lista.map((p) => `<tr><td>${esc(p.nombre)}</td><td class="num"><span class="etiqueta etiqueta-alerta">${cantidadTexto(p.existencia, p.granel)}</span></td><td class="num">${cantidadTexto(p.minimo, p.granel)}</td></tr>`).join('')}
      </tbody></table>`
    : '<p class="lista-vacia">Nada se está acabando. Para recibir avisos, pon un mínimo a tus productos en Productos.</p>';
}
$('#btn-imprimir-surtir').onclick = () => imprimir(`
  ${encabezadoImpresion()}
  <div class="t-centro">Lista para surtir · ${new Date().toLocaleDateString('es-MX')}</div><hr>
  ${listaPorSurtir.map((p) => `<div class="t-fila"><span>[ ] ${esc(p.nombre)}</span><span>${cantidadTexto(p.existencia, p.granel)}</span></div>`).join('')}`);

// =====================================================================
// AJUSTES
// =====================================================================

pantallas.ajustes = {
  async mostrar() {
    const f = $('#form-ajustes');
    for (const [k, v] of Object.entries(estado.ajustes)) if (f.elements[k]) f.elements[k].value = v;
    try {
      $('#ruta-datos').textContent = await api.RutaDatos();
      $('#ruta-respaldos').textContent = await api.RutaRespaldos();
    } catch (e) { fallo(e); }
  },
};

$('#form-ajustes').addEventListener('submit', async (e) => {
  e.preventDefault();
  const f = e.target;
  const aj = {
    nombreTienda: f.elements.nombreTienda.value.trim() || 'Mi tiendita',
    direccion: f.elements.direccion.value.trim(),
    telefono: f.elements.telefono.value.trim(),
    mensajeTicket: f.elements.mensajeTicket.value.trim(),
  };
  try {
    await api.GuardarAjustes(aj);
    estado.ajustes = aj;
    pintarNombreTienda();
    avisar('Datos guardados');
  } catch (err) { fallo(err); }
});

$('#btn-respaldar').onclick = async () => {
  try {
    const ruta = await api.Respaldar();
    if (ruta) avisar(`Respaldo guardado en ${ruta}`);
  } catch (e) { fallo(e); }
};

$('#btn-restaurar').onclick = async () => {
  abrirModal({
    titulo: 'Restaurar respaldo',
    cuerpo: `<p>Se reemplazarán <strong>todos</strong> los productos, ventas y cortes actuales
      por los del respaldo que elijas. Lo que tengas ahora se perderá.</p>
      <p>¿Quieres continuar?</p>`,
    acciones: `<button type="button" class="btn btn-sutil" data-cerrar>Cancelar</button>
      <button type="submit" class="btn btn-primario">Sí, restaurar</button>`,
    async alEnviar() {
      const ruta = await api.Restaurar();
      if (!ruta) { cerrarModal(); return; } // canceló el diálogo de archivo
      localStorage.removeItem('tiendita.ticket'); // el ticket viejo ya no aplica
      cerrarModal(false);
      avisar('Datos restaurados');
      setTimeout(() => window.location.reload(), 800);
    },
  });
};

function pintarNombreTienda() {
  $('#nombre-tienda').textContent = estado.ajustes.nombreTienda;
  document.title = `${estado.ajustes.nombreTienda} · Tiendita`;
}

// =====================================================================
// IMPRESIÓN
// =====================================================================

function encabezadoImpresion() {
  const a = estado.ajustes;
  return `<div class="t-centro t-grande">${esc(a.nombreTienda)}</div>
    ${a.direccion ? `<div class="t-centro">${esc(a.direccion)}</div>` : ''}
    ${a.telefono ? `<div class="t-centro">Tel. ${esc(a.telefono)}</div>` : ''}`;
}

function imprimir(html) {
  $('#impresion').innerHTML = html;
  window.print();
}

function imprimirTicket(v) {
  imprimir(`
    ${encabezadoImpresion()}
    <hr>
    <div>Ticket ${v.id}</div><div>${aFecha(v.fecha).toLocaleString('es-MX')}</div>
    ${v.cancelada ? '<div class="t-centro t-grande">CANCELADO</div>' : ''}
    <hr>
    ${v.items.map((l) => `
      <div>${esc(l.nombre)}</div>
      <div class="t-fila"><span>&nbsp;&nbsp;${cantidadTexto(l.cantidad, !Number.isInteger(l.cantidad))} x ${pesos(l.precio)}</span><span>${pesos(l.subtotal)}</span></div>`).join('')}
    <hr>
    <div class="t-fila t-total"><span>TOTAL</span><span>${pesos(v.total)}</span></div>
    ${v.metodo === 'efectivo'
      ? `<div class="t-fila"><span>Efectivo</span><span>${pesos(v.pago)}</span></div>
         <div class="t-fila"><span>Cambio</span><span>${pesos(v.cambio)}</span></div>`
      : `<div class="t-fila"><span>Pago con ${v.metodo}</span><span>${pesos(v.total)}</span></div>`}
    <hr>
    ${estado.ajustes.mensajeTicket ? `<div class="t-centro">${esc(estado.ajustes.mensajeTicket)}</div>` : ''}`);
}

function imprimirCorte(c) {
  const fila = (a, b) => `<div class="t-fila"><span>${a}</span><span>${b}</span></div>`;
  imprimir(`
    ${encabezadoImpresion()}
    <hr><div class="t-centro t-grande">Corte de caja</div>
    <div>Desde ${aFecha(c.abiertoEn).toLocaleString('es-MX')}</div>
    <div>Hasta ${aFecha(c.cerradoEn).toLocaleString('es-MX')}</div><hr>
    ${fila('Ventas', c.numVentas)}
    ${fila('Efectivo', pesos(c.ventasEfectivo))}
    ${fila('Tarjeta', pesos(c.ventasTarjeta))}
    ${fila('Transferencia', pesos(c.ventasTransferencia))}<hr>
    ${fila('Fondo inicial', pesos(c.fondo))}
    ${fila('+ Ventas efectivo', pesos(c.ventasEfectivo))}
    ${fila('+ Entradas', pesos(c.entradas))}
    ${fila('- Salidas', pesos(c.salidas))}
    <div class="t-fila t-total"><span>Debía haber</span><span>${pesos(c.esperado)}</span></div>
    ${fila('Contado', pesos(c.contado))}
    ${fila('Diferencia', c.diferencia === 0 ? 'Cuadró' : pesos(c.diferencia))}
    ${c.notas ? `<hr><div>${esc(c.notas)}</div>` : ''}`);
}

// =====================================================================
// TECLADO
// =====================================================================

const TECLAS_PANTALLA = { F1: 'vender', F2: 'productos', F3: 'caja', F4: 'reportes' };

document.addEventListener('keydown', (e) => {
  if (TECLAS_PANTALLA[e.key]) { e.preventDefault(); return irA(TECLAS_PANTALLA[e.key]); }
  if (e.key === 'F5') { e.preventDefault(); return; } // no recargar por accidente

  if (modal) {
    const escribible = e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey;
    if (modal.soltarAlEscribir && escribible && e.target.tagName !== 'INPUT') {
      cerrarModal(); // el foco pasa al buscador y la tecla cae ahí
      return;
    }
    if (e.key === 'Escape') { e.preventDefault(); cerrarModal(); }
    if (e.key === 'Tab') atraparFoco(e);
    return;
  }

  if (estado.pantalla !== 'vender') return;
  const enBuscador = e.target === buscar;
  if (e.key === 'F12') { e.preventDefault(); return cobrar(); }
  if (e.key === 'F8') { e.preventDefault(); return abrirVarios(); }

  if (enBuscador) {
    if (e.key === 'ArrowDown') { e.preventDefault(); moverSeleccion(1); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); moverSeleccion(-1); }
    else if (e.key === 'Enter') { e.preventDefault(); confirmarEntrada(); }
    else if (e.key === 'Escape') { limpiarBuscador(); }
    else if ((e.key === '+' || e.key === '-') && buscar.value === '' && estado.ticket.length) {
      // + y - con el buscador vacío cambian la cantidad del último producto
      e.preventDefault();
      const l = estado.ticket.at(-1);
      if (!l.granel) {
        l.cantidad = e.key === '+' ? l.cantidad + 1 : Math.max(1, l.cantidad - 1);
        pintarTicket(l.clave);
      }
    }
    return;
  }
  // Si el lector de códigos escribe mientras el foco está en otro lado, mandarlo al buscador.
  const escribible = e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey;
  if (escribible && !['INPUT', 'TEXTAREA', 'SELECT'].includes(e.target.tagName)) buscar.focus();
});

function atraparFoco(e) {
  const enfocables = $$('input:not([type=hidden]), button:not([disabled]), select, textarea', modal.form)
    .filter((el) => el.offsetParent !== null);
  if (!enfocables.length) return;
  const primero = enfocables[0], ultimo = enfocables.at(-1);
  if (e.shiftKey && document.activeElement === primero) { e.preventDefault(); ultimo.focus(); }
  else if (!e.shiftKey && document.activeElement === ultimo) { e.preventDefault(); primero.focus(); }
}

buscar.addEventListener('blur', () => setTimeout(() => {
  if (document.activeElement !== buscar) ocultarResultados();
}, 100));

// =====================================================================
// ARRANQUE
// =====================================================================

$$('.nav').forEach((b) => (b.onclick = () => irA(b.dataset.pantalla)));

function pintarReloj() {
  const ahora = new Date();
  $('#reloj').innerHTML = `<strong>${ahora.toLocaleTimeString('es-MX', { hour: 'numeric', minute: '2-digit' })}</strong>
    ${ahora.toLocaleDateString('es-MX', { weekday: 'long', day: 'numeric', month: 'long' })}`;
}

async function iniciar() {
  // Wails crea window.go al arrancar; por si tarda un instante, lo esperamos.
  for (let i = 0; i < 50 && !window.go?.app?.App; i++) await new Promise((r) => setTimeout(r, 40));
  pintarReloj();
  setInterval(pintarReloj, 20_000);
  try {
    const guardado = JSON.parse(localStorage.getItem('tiendita.ticket') || '[]');
    if (Array.isArray(guardado)) estado.ticket = guardado;
  } catch { /* ticket guardado dañado: empezamos vacío */ }
  pintarTicket();
  try {
    estado.ajustes = await api.LeerAjustes();
  } catch (e) { fallo(e); }
  try {
    $('#acerca-de').textContent = `Tiendita ${await api.Version()}. Gratis, funciona sin internet y tus datos nunca salen de esta computadora.`;
  } catch { /* si no se puede leer la versión, queda el texto por defecto */ }
  pintarNombreTienda();
  actualizarContadorPoca();
  irA('vender');
}

if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', iniciar);
else iniciar();
