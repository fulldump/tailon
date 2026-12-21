// Queues UI (tailon, queues.<domain>). Vue 3 (vendored global build), hash
// routes, styled by the shared hola-ui kit. The shell (<hola-shell>) owns the
// session bar and the active project, sent as X-Project on every API call.
'use strict';

// Texts (es), grouped per screen so they are easy to extract for i18n.
const T = {
    common: {
        locale: 'es-ES',
        appName: 'Colas',
        project: 'Proyecto {name}',
        refresh: 'Actualizar',
        cancel: 'Cancelar',
        close: 'Cerrar',
        copy: 'Copiar',
        copied: 'Copiado al portapapeles',
        copyFailed: 'No se pudo copiar al portapapeles',
        retry: 'Reintentar',
        loading: 'Cargando…',
    },
    gate: {
        signInTitle: 'Inicia sesión para ver tus colas',
        signInText: 'Tu sesión de hola.cloud no está activa en este servicio.',
        signIn: 'Iniciar sesión',
        noProjectTitle: 'Elige un proyecto',
        noProjectText: 'Las colas pertenecen a un proyecto. Elige uno en la barra superior o crea tu primer proyecto en la consola.',
        noProjectEmbedText: 'Las colas pertenecen a un proyecto. Ábrelas desde un proyecto de la consola.',
        toConsole: 'Ir a la consola',
        connection: 'Configurar conexión',
    },
    list: {
        title: 'Colas',
        create: 'Crear cola',
        search: 'Buscar colas',
        loading: 'Cargando colas…',
        loadFailed: 'No se pudieron cargar las colas',
        emptyTitle: 'Todavía no hay colas',
        emptyText: 'Una cola guarda mensajes JSON hasta que alguien los lee. Úsala para repartir trabajo entre tus aplicaciones.',
        noMatch: 'Ninguna cola coincide con «{q}».',
        pending: ['{n} pendiente', '{n} pendientes'],
        stats: '{w} escritos · {r} leídos',
        delete: 'Eliminar la cola {name}',
        connection: 'Conexión',
        customConnection: 'Conexión personalizada',
        memoryNote: 'Las colas viven en memoria: se vacían si el servicio se reinicia.',
    },
    home: {
        title: 'Elige una cola',
        text: 'Selecciona una cola de la lista para enviar y leer mensajes, o crea una nueva.',
    },
    create: {
        title: 'Crear cola',
        name: 'Nombre',
        namePlaceholder: 'emails',
        nameHint: 'Sin espacios, «/» ni «:». Máximo 128 caracteres.',
        nameInvalid: 'El nombre no puede estar vacío ni tener espacios, «/» o «:» (máximo 128 caracteres).',
        exists: 'Ya existe una cola con ese nombre en este proyecto.',
        submit: 'Crear cola',
        submitting: 'Creando…',
        failed: 'No se pudo crear la cola',
        done: 'Cola «{name}» creada',
    },
    remove: {
        title: '¿Eliminar la cola?',
        text: 'Se eliminará «{name}» y se perderán sus mensajes pendientes. Esta acción no se puede deshacer.',
        pending: ['Tiene {n} mensaje pendiente.', 'Tiene {n} mensajes pendientes.'],
        submit: 'Eliminar',
        submitting: 'Eliminando…',
        failed: 'No se pudo eliminar la cola',
        done: 'Cola «{name}» eliminada',
    },
    queue: {
        back: 'Colas',
        notFoundTitle: 'Esta cola no existe',
        notFoundText: 'Puede que se haya eliminado, que el servicio se haya reiniciado o que pertenezca a otro proyecto.',
        loadFailed: 'No se pudo abrir la cola',
        pending: 'Pendientes',
        writes: 'Escritos',
        reads: 'Leídos',
        clients: 'Conexiones',
        delete: 'Eliminar',
        // send
        sendTitle: 'Enviar mensajes',
        sendMode: 'Formato',
        modeJSON: 'Un mensaje JSON',
        modeLines: 'Varios mensajes (JSON Lines)',
        messageLabel: 'Mensaje',
        messagesLabel: 'Mensajes, uno por línea',
        sendHint: 'Ctrl+Enter envía.',
        invalidJSON: 'JSON no válido: {error}',
        invalidLine: 'Línea {n}: JSON no válido ({error})',
        emptyMessage: 'Escribe al menos un mensaje.',
        send: 'Enviar',
        sending: 'Enviando…',
        sent: ['{n} mensaje enviado', '{n} mensajes enviados'],
        sendFailed: 'No se pudo enviar',
        // read
        readTitle: 'Leer mensajes',
        readWarning: 'Leer consume los mensajes: salen de la cola y ningún otro lector los recibirá.',
        readCount: 'Cuántos',
        readWait: 'Espera máxima (s)',
        readWaitHint: 'Si no llegan más mensajes en este tiempo, la lectura termina.',
        read: 'Leer',
        reading: 'Leyendo…',
        stop: 'Detener',
        live: 'En directo',
        liveStart: 'Seguir en directo',
        liveStop: 'Parar el directo',
        liveHint: 'Recibe cada mensaje nuevo en cuanto llega, hasta que lo pares.',
        readDone: ['{n} mensaje leído', '{n} mensajes leídos'],
        readTimeout: ['No llegaron más mensajes: {n} leído', 'No llegaron más mensajes: {n} leídos'],
        readFailed: 'No se pudo leer',
        liveFailed: 'Se cortó el directo',
        // received
        receivedTitle: 'Mensajes recibidos',
        receivedCount: ['{n} mensaje', '{n} mensajes'],
        receivedCapped: 'Se muestran los últimos {n}.',
        receivedEmpty: 'Todavía no has leído mensajes. Usa «Leer» o «Seguir en directo».',
        clear: 'Limpiar',
        receivedAt: 'Recibido {time}',
        // clients
        clientsTitle: 'Conexiones activas',
        clientsEmpty: 'Nadie está leyendo ni escribiendo en esta cola ahora mismo.',
        colStart: 'Desde',
        colIP: 'IP',
        colReads: 'Leídos',
        colWrites: 'Escritos',
        // cli
        cliTitle: 'Desde la línea de comandos',
        cliText: 'Usa una API key del proyecto (cabeceras Api-Key y Api-Secret). Créala en',
        cliProjects: 'Proyectos',
        cliRead: '# Leer (consume) los 10 siguientes; sin Limit sigue en directo',
        cliWrite: '# Escribir: un mensaje JSON por línea',
    },
    conn: {
        title: 'Conexión',
        text: 'Por defecto la UI habla con la API de este mismo sitio con tu sesión y el proyecto elegido. Cámbialo solo para usar otra instalación o una credencial propia.',
        baseURL: 'URL de la API',
        baseURLHint: 'Vacío = este sitio ({origin}).',
        header: 'Cabecera extra',
        headerPlaceholder: 'Api-Key (opcional)',
        value: 'Valor',
        valuePlaceholder: 'Valor de la cabecera',
        valueHint: 'Se guarda en este navegador (localStorage).',
        test: 'Probar conexión',
        testing: 'Probando…',
        testOK: 'Conectado como {who}',
        testProject: 'proyecto {project}',
        testRoles: 'roles: {roles}',
        testFailed: 'No se pudo conectar',
        save: 'Guardar',
        reset: 'Restablecer',
        saved: 'Conexión guardada',
    },
    errors: {
        network: 'No se pudo conectar con el servicio.',
        forbidden: 'Solo los propietarios del proyecto pueden crear, eliminar, escribir o leer colas.',
        notFound: 'La cola no existe.',
        unexpected: 'Respuesta inesperada del servidor (HTTP {status}).',
    },
};

// fmt('Hola {name}', {name: 'x'}) and plural(['{n} a', '{n} as'], n)
function fmt(text, values) {
    return String(text).replace(/\{(\w+)\}/g, function (all, key) {
        return values && values[key] !== undefined ? values[key] : all;
    });
}

function plural(forms, n) {
    return fmt(n === 1 ? forms[0] : forms[1], { n: formatNumber(n) });
}

function formatNumber(n) {
    return Number(n || 0).toLocaleString(T.common.locale);
}

function formatTime(date) {
    return date.toLocaleTimeString(T.common.locale, { hour: '2-digit', minute: '2-digit', second: '2-digit' });
}

function formatSince(iso) {
    const d = new Date(iso);
    if (isNaN(d)) return '';
    const sameDay = d.toDateString() === new Date().toDateString();
    return sameDay ? formatTime(d) : d.toLocaleString(T.common.locale);
}

// Queue names: the API only forbids '' and '/'; the UI also rejects spaces
// and ':' (it separates the name from the action in /v1/queues/<name>:read).
const QUEUE_NAME = /^[^\s/:]{1,128}$/;

const MAX_MESSAGES = 500; // kept in the "received" list
const POLL_MS = 5000; // stats and clients of the open queue

// ---------------------------------------------------------------------------
// Connection settings (advanced). Default: same origin, session + X-Project.

const CONN_KEY = 'queues.connection';

function loadConnection() {
    try {
        const c = JSON.parse(localStorage.getItem(CONN_KEY) || '{}');
        return { baseURL: String(c.baseURL || ''), header: String(c.header || ''), value: String(c.value || '') };
    } catch (e) {
        return { baseURL: '', header: '', value: '' };
    }
}

function saveConnection(c) {
    const clean = { baseURL: c.baseURL.trim().replace(/\/+$/, ''), header: c.header.trim(), value: c.value.trim() };
    if (!clean.baseURL && !clean.header) localStorage.removeItem(CONN_KEY);
    else localStorage.setItem(CONN_KEY, JSON.stringify(clean));
    return clean;
}

// ---------------------------------------------------------------------------
// State

const { createApp, reactive, ref, computed, watch, nextTick, onMounted, onBeforeUnmount } = Vue;

const params = new URLSearchParams(location.search);

const state = reactive({
    ready: false,
    shell: false, // the kit loaded and <hola-shell> is on the page
    embed: params.has('embed'),
    user: undefined, // undefined: unknown, null: signed out
    project: params.get('project') || '',
    projectName: '',
    signedOut: false, // the API answered 401
    noProject: false, // the API answered 403 project_required
    connection: loadConnection(),
    route: parseRoute(),
    wide: window.matchMedia('(min-width: 900px)').matches,
    // queue list
    queues: [],
    stats: {}, // name -> {len, reads, writes}
    listLoading: false,
    listLoaded: false,
    listError: '',
    // dialogs and toasts
    createOpen: false,
    removeTarget: '',
    connOpen: false,
    toasts: [],
});

function customConnection() {
    return !!(state.connection.baseURL || (state.connection.header && state.connection.value));
}

function apiBase() {
    return state.connection.baseURL || '';
}

function publicBase() {
    return state.connection.baseURL || location.origin;
}

let toastId = 0;
function toast(message, type) {
    const id = ++toastId;
    state.toasts.push({ id: id, message: message, type: type || 'success' });
    setTimeout(function () {
        const i = state.toasts.findIndex(function (t) { return t.id === id; });
        if (i >= 0) state.toasts.splice(i, 1);
    }, type === 'error' ? 7000 : 3500);
}

function loginURL() {
    return window.HolaUI ? HolaUI.loginURL() : '/auth/login?return_to=' + encodeURIComponent(location.pathname + location.search + location.hash);
}

function serviceURL(id) {
    return window.HolaUI ? HolaUI.serviceURL(id, state.project) : '';
}

// ---------------------------------------------------------------------------
// Routes: #/ (list), #/queues/<name> (queue). #/queue/<name> = old links.

function parseRoute() {
    const hash = location.hash.replace(/^#/, '') || '/';
    const m = /^\/queues?\/([^/?]+)/.exec(hash);
    if (m) {
        let name = m[1];
        try { name = decodeURIComponent(name); } catch (e) { /* keep raw */ }
        return { name: 'queue', queue: name };
    }
    return { name: 'home', queue: '' };
}

function queueHash(name) {
    return '#/queues/' + encodeURIComponent(name);
}

function go(hash, replace) {
    if (replace) {
        history.replaceState(history.state, '', location.pathname + location.search + hash);
        state.route = parseRoute();
    } else {
        location.hash = hash;
    }
}

window.addEventListener('hashchange', function () {
    const r = parseRoute();
    // canonical form for old links (#/queue/<name>)
    if (r.name === 'queue' && !/^#\/queues\//.test(location.hash)) {
        go(queueHash(r.queue), true);
        return;
    }
    state.route = r;
});

window.matchMedia('(min-width: 900px)').addEventListener('change', function (e) { state.wide = e.matches; });

// ---------------------------------------------------------------------------
// API

class ApiError extends Error {
    constructor(status, code, message, hint) {
        super(message);
        this.status = status;
        this.code = code || '';
        this.hint = hint || '';
    }
}

function apiHeaders(extra) {
    const h = Object.assign({ Accept: 'application/json' }, extra || {});
    if (state.project) h['X-Project'] = state.project;
    const c = state.connection;
    if (c.header && c.value) h[c.header] = c.value;
    return h;
}

async function toApiError(res) {
    let body = null;
    try { body = await res.json(); } catch (e) { /* not JSON */ }
    const e = body && typeof body.error === 'object' ? body.error : null;
    const err = new ApiError(res.status, e && e.code, (e && e.message) || fmt(T.errors.unexpected, { status: res.status }), e && e.hint);
    if (res.status === 401) state.signedOut = true;
    if (res.status === 403 && err.code === 'project_required') state.noProject = true;
    if (res.status === 403 && err.code === 'forbidden') err.message = T.errors.forbidden;
    // the hint of hola.cloud errors says what to do
    else if (err.hint && e && e.message) err.message += '. ' + err.hint;
    return err;
}

// api(method, path, {body, headers, signal, stream}) -> parsed body, or the
// Response itself with stream: true.
async function api(method, path, opts) {
    opts = opts || {};
    const headers = apiHeaders(opts.headers);
    if (opts.body !== undefined && !headers['Content-Type']) headers['Content-Type'] = 'application/json';
    let res;
    try {
        res = await fetch(apiBase() + path, { method: method, headers: headers, body: opts.body, signal: opts.signal, cache: 'no-store' });
    } catch (e) {
        if (e && e.name === 'AbortError') throw e;
        throw new ApiError(0, 'network', T.errors.network);
    }
    if (!res.ok) throw await toApiError(res);
    if (opts.stream) return res;
    const text = await res.text();
    if (!text) return null;
    try { return JSON.parse(text); } catch (e) { return text; }
}

function queuePath(name, action) {
    return '/v1/queues/' + encodeURIComponent(name) + (action ? ':' + action : '');
}

async function loadQueues() {
    state.listLoading = true;
    state.listError = '';
    try {
        const names = await api('GET', '/v1/queues');
        state.queues = (Array.isArray(names) ? names : []).slice().sort(function (a, b) { return a.localeCompare(b); });
        state.listLoaded = true;
        // stats of every queue (in parallel, errors ignored: the list is what matters)
        await Promise.all(state.queues.slice(0, 200).map(loadStats));
    } catch (e) {
        state.listError = e.message;
    } finally {
        state.listLoading = false;
    }
}

async function loadStats(name) {
    try {
        const s = await api('GET', queuePath(name));
        if (s && typeof s === 'object') state.stats[name] = s;
        return s;
    } catch (e) {
        return null;
    }
}

// readStream reads JSON Lines from <queue>:read until limit messages arrived
// (sent as the Limit header, so the server never consumes more), the server
// ends the response, nothing arrives in idleMs, or signal aborts. Resolves to
// {count, reason: 'done' | 'idle' | 'aborted'}.
async function readStream(name, o) {
    const ctl = new AbortController();
    const abort = function () { ctl.abort(); };
    if (o.signal) {
        if (o.signal.aborted) return { count: 0, reason: 'aborted' };
        o.signal.addEventListener('abort', abort);
    }
    let idle = false;
    let timer = null;
    const arm = function () {
        if (!o.idleMs) return;
        clearTimeout(timer);
        timer = setTimeout(function () { idle = true; ctl.abort(); }, o.idleMs);
    };
    let count = 0;
    try {
        arm();
        const headers = { Accept: 'application/x-ndjson, application/json' };
        if (o.limit) headers.Limit = String(o.limit);
        const res = await api('GET', queuePath(name, 'read'), { headers: headers, signal: ctl.signal, stream: true });
        const reader = res.body.getReader();
        const decoder = new TextDecoder();
        let buffer = '';
        for (;;) {
            const chunk = await reader.read().catch(function (e) {
                if (e && e.name === 'AbortError') throw e;
                // the connection dropped while reading (the browser says "network error")
                throw new ApiError(0, 'network', T.errors.network);
            });
            if (chunk.done) break;
            arm();
            buffer += decoder.decode(chunk.value, { stream: true });
            let i;
            while ((i = buffer.indexOf('\n')) >= 0) {
                const line = buffer.slice(0, i);
                buffer = buffer.slice(i + 1);
                if (!line.trim()) continue;
                count++;
                o.onMessage(line);
            }
        }
        if (buffer.trim()) { count++; o.onMessage(buffer); }
        return { count: count, reason: 'done' };
    } catch (e) {
        if (e && e.name === 'AbortError') return { count: count, reason: idle ? 'idle' : 'aborted' };
        throw e;
    } finally {
        clearTimeout(timer);
        if (o.signal) o.signal.removeEventListener('abort', abort);
    }
}

// parseMessages turns the textarea into JSON Lines (one compact JSON value
// per line), or throws an Error with a readable message.
function parseMessages(text, mode) {
    if (mode === 'json') {
        if (!text.trim()) throw new Error(T.queue.emptyMessage);
        try {
            return [JSON.stringify(JSON.parse(text))];
        } catch (e) {
            throw new Error(fmt(T.queue.invalidJSON, { error: e.message }));
        }
    }
    const out = [];
    text.split('\n').forEach(function (line, i) {
        if (!line.trim()) return;
        try {
            out.push(JSON.stringify(JSON.parse(line)));
        } catch (e) {
            throw new Error(fmt(T.queue.invalidLine, { n: i + 1, error: e.message }));
        }
    });
    if (!out.length) throw new Error(T.queue.emptyMessage);
    return out;
}

// prettyMessage: short messages as they came (one line), long ones indented.
function prettyMessage(line) {
    if (line.length <= 100) return line;
    try { return JSON.stringify(JSON.parse(line), null, 2); } catch (e) { return line; }
}

async function copyText(text) {
    try {
        await navigator.clipboard.writeText(text);
        toast(T.common.copied);
    } catch (e) {
        toast(T.common.copyFailed, 'error');
    }
}

// ---------------------------------------------------------------------------
// Components

// Dialog wraps <dialog class="hola-dialog">: open prop -> showModal(),
// Escape / backdrop / close -> emits close.
const HDialog = {
    props: { open: Boolean, labelledby: String },
    emits: ['close'],
    setup(props, ctx) {
        const el = ref(null);
        function sync() {
            const d = el.value;
            if (!d) return;
            if (props.open && !d.open) {
                d.showModal();
                nextTick(function () {
                    const first = d.querySelector('[autofocus], input, select, textarea, button');
                    if (first) first.focus();
                });
            } else if (!props.open && d.open) d.close();
        }
        watch(function () { return props.open; }, sync);
        onMounted(sync);
        function onClick(e) { if (e.target === el.value) ctx.emit('close'); }
        return { el: el, onClick: onClick };
    },
    template: `
      <dialog ref="el" class="hola-dialog q-dialog" :aria-labelledby="labelledby" @close="$emit('close')" @cancel.prevent="$emit('close')" @click="onClick">
        <slot v-if="open"></slot>
      </dialog>`,
};

const Gate = {
    props: { kind: String },
    setup() {
        return {
            t: T.gate,
            loginURL: loginURL(),
            consoleURL: serviceURL('console'),
            embed: state.embed,
            openConnection: function () { state.connOpen = true; },
        };
    },
    template: `
      <main class="hola-container q-gate">
        <div v-if="kind === 'loading'" class="hola-loading" role="status"><span class="hola-spinner">{{ $root.t.common.loading }}</span></div>
        <div v-else-if="kind === 'signin'" class="hola-empty">
          <span class="hola-empty__icon" aria-hidden="true">⇄</span>
          <h1 class="hola-empty__title">{{ t.signInTitle }}</h1>
          <p class="hola-empty__text">{{ t.signInText }}</p>
          <div class="hola-empty__actions">
            <a class="hola-btn hola-btn--primary" :href="loginURL">{{ t.signIn }}</a>
            <button type="button" class="hola-btn hola-btn--ghost" @click="openConnection">{{ t.connection }}</button>
          </div>
        </div>
        <div v-else class="hola-empty">
          <span class="hola-empty__icon" aria-hidden="true">⇄</span>
          <h1 class="hola-empty__title">{{ t.noProjectTitle }}</h1>
          <p class="hola-empty__text">{{ embed ? t.noProjectEmbedText : t.noProjectText }}</p>
          <div class="hola-empty__actions">
            <a v-if="consoleURL" class="hola-btn hola-btn--primary" :href="consoleURL">{{ t.toConsole }}</a>
            <button type="button" class="hola-btn hola-btn--ghost" @click="openConnection">{{ t.connection }}</button>
          </div>
        </div>
      </main>`,
};

const QueueList = {
    setup() {
        const filter = ref('');
        const filtered = computed(function () {
            const q = filter.value.trim().toLowerCase();
            return q ? state.queues.filter(function (n) { return n.toLowerCase().indexOf(q) >= 0; }) : state.queues;
        });
        return {
            t: T.list, state: state, filter: filter, filtered: filtered,
            queueHash: queueHash, plural: plural, fmt: fmt, formatNumber: formatNumber,
            customConnection: computed(customConnection),
            refresh: loadQueues,
            create: function () { state.createOpen = true; },
            remove: function (name) { state.removeTarget = name; },
            openConnection: function () { state.connOpen = true; },
        };
    },
    template: `
      <aside class="q-sidebar" :aria-label="t.title">
        <div class="hola-page-header q-sidebar__header">
          <div>
            <h1 class="hola-page-header__title">{{ t.title }}</h1>
            <p class="hola-page-header__subtitle">
              <span v-if="state.projectName">{{ fmt($root.t.common.project, {name: state.projectName}) }}</span>
              <span v-if="customConnection" class="hola-badge hola-badge--warning">{{ t.customConnection }}</span>
            </p>
          </div>
          <div class="hola-page-header__actions">
            <button type="button" class="hola-btn hola-btn--icon hola-btn--ghost" :title="$root.t.common.refresh" :aria-label="$root.t.common.refresh" :disabled="state.listLoading" @click="refresh">↻</button>
            <button type="button" class="hola-btn hola-btn--primary" @click="create">{{ t.create }}</button>
          </div>
        </div>

        <div v-if="state.queues.length > 6" class="hola-field q-search">
          <label class="hola-visually-hidden" for="q-search">{{ t.search }}</label>
          <input id="q-search" v-model="filter" class="hola-input" type="search" :placeholder="t.search">
        </div>

        <div v-if="state.listError" class="hola-alert hola-alert--danger" role="alert">
          <p class="hola-alert__title">{{ t.loadFailed }}</p>
          <p>{{ state.listError }}</p>
          <p><button type="button" class="hola-btn hola-btn--sm" @click="refresh">{{ $root.t.common.retry }}</button></p>
        </div>
        <div v-else-if="!state.listLoaded" class="hola-loading" role="status"><span class="hola-spinner">{{ t.loading }}</span></div>
        <div v-else-if="!state.queues.length" class="hola-empty">
          <span class="hola-empty__icon" aria-hidden="true">⇄</span>
          <h2 class="hola-empty__title">{{ t.emptyTitle }}</h2>
          <p class="hola-empty__text">{{ t.emptyText }}</p>
          <div class="hola-empty__actions"><button type="button" class="hola-btn hola-btn--primary" @click="create">{{ t.create }}</button></div>
        </div>
        <template v-else>
          <p v-if="!filtered.length" class="hola-muted" role="status">{{ fmt(t.noMatch, {q: filter}) }}</p>
          <ul v-else class="hola-list q-list">
            <li v-for="name in filtered" :key="name" class="q-list__row">
              <a class="hola-list__item" :href="queueHash(name)" :aria-current="state.route.queue === name ? 'page' : null" :class="{ 'is-active': state.route.queue === name }">
                <span class="hola-list__main">
                  <span class="hola-list__title hola-truncate">{{ name }}</span>
                  <span v-if="state.stats[name]" class="hola-list__meta">{{ fmt(t.stats, {w: formatNumber(state.stats[name].writes), r: formatNumber(state.stats[name].reads)}) }}</span>
                </span>
                <span v-if="state.stats[name]" class="hola-badge" :class="{ 'hola-badge--primary': state.stats[name].len > 0 }">{{ plural(t.pending, state.stats[name].len) }}</span>
              </a>
              <button type="button" class="hola-btn hola-btn--icon hola-btn--ghost hola-btn--sm q-list__delete" :title="fmt(t.delete, {name})" :aria-label="fmt(t.delete, {name})" @click="remove(name)">×</button>
            </li>
          </ul>
        </template>

        <div class="q-sidebar__footer">
          <p class="hola-hint">{{ t.memoryNote }}</p>
          <button type="button" class="hola-btn hola-btn--ghost hola-btn--sm" @click="openConnection">{{ t.connection }}</button>
        </div>
      </aside>`,
};

const Home = {
    setup() { return { t: T.home, state: state, create: function () { state.createOpen = true; } }; },
    template: `
      <div class="q-home">
        <div class="hola-empty">
          <span class="hola-empty__icon" aria-hidden="true">⇄</span>
          <h2 class="hola-empty__title">{{ t.title }}</h2>
          <p class="hola-empty__text">{{ t.text }}</p>
          <div class="hola-empty__actions"><button type="button" class="hola-btn hola-btn--primary" @click="create">{{ $root.t.list.create }}</button></div>
        </div>
      </div>`,
};

const QueueView = {
    props: { name: String },
    setup(props) {
        const t = T.queue;
        const info = ref(null);
        const loading = ref(true);
        const notFound = ref(false);
        const error = ref('');
        const clients = ref([]);

        // send
        const mode = ref('json');
        const text = ref('{"hello": "world"}');
        const sendError = ref('');
        const sending = ref(false);

        // read
        const count = ref(10);
        const waitSeconds = ref(10);
        const reading = ref(false);
        const live = ref(false);
        const readError = ref('');
        const readNote = ref('');
        const messages = ref([]);
        const received = ref(0);
        let seq = 0;
        let controller = null;

        function addMessage(line) {
            received.value++;
            messages.value.unshift({ id: ++seq, at: formatTime(new Date()), text: prettyMessage(line) });
            if (messages.value.length > MAX_MESSAGES) messages.value.length = MAX_MESSAGES;
        }

        async function refresh(quiet) {
            if (!quiet) error.value = '';
            try {
                const [s, c] = await Promise.all([
                    api('GET', queuePath(props.name)),
                    api('GET', '/v1/clients').catch(function () { return null; }),
                ]);
                info.value = s;
                notFound.value = false;
                if (s) state.stats[props.name] = s;
                if (c && typeof c === 'object') {
                    clients.value = Object.values(c)
                        .filter(function (x) { return x.queue === props.name; })
                        .sort(function (a, b) { return String(a.start).localeCompare(String(b.start)); });
                }
            } catch (e) {
                if (e.status === 404) notFound.value = true;
                else if (!quiet) error.value = e.message;
            } finally {
                loading.value = false;
            }
        }

        function stopReading() {
            live.value = false;
            if (controller) controller.abort();
            controller = null;
        }

        async function readBatch() {
            stopReading();
            readError.value = '';
            readNote.value = '';
            const n = Math.max(1, Math.floor(Number(count.value) || 1));
            const wait = Math.max(1, Number(waitSeconds.value) || 10);
            controller = new AbortController();
            reading.value = true;
            try {
                const r = await readStream(props.name, { limit: n, idleMs: wait * 1000, signal: controller.signal, onMessage: addMessage });
                if (r.reason === 'idle') readNote.value = plural(t.readTimeout, r.count);
                else if (r.reason === 'done') readNote.value = plural(t.readDone, r.count);
            } catch (e) {
                readError.value = t.readFailed + ': ' + e.message;
            } finally {
                reading.value = false;
                controller = null;
                refresh(true);
            }
        }

        async function toggleLive() {
            if (live.value) { stopReading(); return; }
            stopReading();
            readError.value = '';
            readNote.value = '';
            const ctl = new AbortController();
            controller = ctl;
            live.value = true;
            refresh(true);
            try {
                // the server ends a read after 1000 messages: reconnect until stopped
                while (live.value && !ctl.signal.aborted) {
                    const r = await readStream(props.name, { signal: ctl.signal, onMessage: addMessage });
                    if (r.reason === 'aborted') break;
                }
            } catch (e) {
                readError.value = t.liveFailed + ': ' + e.message;
            } finally {
                if (controller === ctl) { controller = null; live.value = false; }
                refresh(true);
            }
        }

        async function send() {
            sendError.value = '';
            let lines;
            try {
                lines = parseMessages(text.value, mode.value);
            } catch (e) {
                sendError.value = e.message;
                return;
            }
            sending.value = true;
            try {
                await api('POST', queuePath(props.name, 'write'), { body: lines.join('\n') + '\n' });
                toast(plural(t.sent, lines.length));
                refresh(true);
            } catch (e) {
                sendError.value = t.sendFailed + ': ' + e.message;
            } finally {
                sending.value = false;
            }
        }

        function onSendKey(e) {
            if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') { e.preventDefault(); send(); }
        }

        function setMode(m) {
            if (m === mode.value) return;
            // keep the message: pretty JSON <-> one line per message
            try {
                const msgs = parseMessages(text.value, mode.value);
                text.value = m === 'json' ? JSON.stringify(JSON.parse(msgs[0]), null, 2) : msgs.join('\n');
            } catch (e) { /* leave the text as it is */ }
            mode.value = m;
            sendError.value = '';
        }

        function clear() {
            messages.value = [];
            received.value = 0;
            readNote.value = '';
            readError.value = '';
        }

        const curlRead = computed(function () {
            return t.cliRead + '\ncurl -N -H "Api-Key: $HOLA_API_KEY" -H "Api-Secret: $HOLA_API_SECRET" \\\n  -H "Limit: 10" "' + publicBase() + queuePath(props.name, 'read') + '"';
        });
        const curlWrite = computed(function () {
            return t.cliWrite + '\ncurl -X POST -H "Api-Key: $HOLA_API_KEY" -H "Api-Secret: $HOLA_API_SECRET" \\\n  --data-binary \'{"hello":"world"}\' "' + publicBase() + queuePath(props.name, 'write') + '"';
        });

        let poll = null;
        function reset() {
            stopReading();
            clear();
            info.value = null;
            clients.value = [];
            loading.value = true;
            notFound.value = false;
            error.value = '';
            sendError.value = '';
            refresh();
        }
        watch(function () { return props.name; }, reset);
        onMounted(function () {
            refresh();
            poll = setInterval(function () { if (!document.hidden) refresh(true); }, POLL_MS);
            window.addEventListener('pagehide', stopReading);
        });
        onBeforeUnmount(function () {
            clearInterval(poll);
            stopReading();
            window.removeEventListener('pagehide', stopReading);
        });

        return {
            t: t, state: state, info: info, loading: loading, notFound: notFound, error: error, clients: clients,
            mode: mode, text: text, sendError: sendError, sending: sending, send: send, onSendKey: onSendKey, setMode: setMode,
            count: count, waitSeconds: waitSeconds, reading: reading, live: live, readError: readError, readNote: readNote,
            messages: messages, received: received, readBatch: readBatch, toggleLive: toggleLive, stopReading: stopReading, clear: clear,
            curlRead: curlRead, curlWrite: curlWrite, copyText: copyText,
            refresh: function () { refresh(false); },
            remove: function () { state.removeTarget = props.name; },
            plural: plural, fmt: fmt, formatNumber: formatNumber, formatSince: formatSince,
            projectsURL: serviceURL('projects'),
            maxMessages: MAX_MESSAGES,
        };
    },
    template: `
      <div class="q-queue">
        <a class="hola-btn hola-btn--ghost hola-btn--sm q-back" href="#/">← {{ t.back }}</a>

        <div v-if="loading" class="hola-loading" role="status"><span class="hola-spinner">{{ $root.t.common.loading }}</span></div>
        <div v-else-if="notFound" class="hola-empty">
          <span class="hola-empty__icon" aria-hidden="true">?</span>
          <h1 class="hola-empty__title">{{ t.notFoundTitle }}</h1>
          <p class="hola-empty__text">{{ t.notFoundText }}</p>
          <div class="hola-empty__actions"><a class="hola-btn" href="#/">{{ t.back }}</a></div>
        </div>
        <div v-else-if="error && !info" class="hola-alert hola-alert--danger" role="alert">
          <p class="hola-alert__title">{{ t.loadFailed }}</p>
          <p>{{ error }}</p>
          <p><button type="button" class="hola-btn hola-btn--sm" @click="refresh">{{ $root.t.common.retry }}</button></p>
        </div>
        <template v-else>
          <div class="hola-page-header">
            <div class="q-title">
              <h1 class="hola-page-header__title"><span class="hola-truncate">{{ name }}</span> <span class="hola-badge hola-badge--mono">JSONL</span></h1>
              <dl class="q-stats">
                <div><dt>{{ t.pending }}</dt><dd>{{ formatNumber(info && info.len) }}</dd></div>
                <div><dt>{{ t.writes }}</dt><dd>{{ formatNumber(info && info.writes) }}</dd></div>
                <div><dt>{{ t.reads }}</dt><dd>{{ formatNumber(info && info.reads) }}</dd></div>
                <div><dt>{{ t.clients }}</dt><dd>{{ formatNumber(clients.length) }}</dd></div>
              </dl>
            </div>
            <div class="hola-page-header__actions">
              <button type="button" class="hola-btn" @click="refresh">{{ $root.t.common.refresh }}</button>
              <button type="button" class="hola-btn hola-btn--danger-outline" @click="remove">{{ t.delete }}</button>
            </div>
          </div>
          <div v-if="error" class="hola-alert hola-alert--danger" role="alert"><p>{{ error }}</p></div>

          <div class="q-grid">
            <section class="hola-card q-read" aria-labelledby="q-read-title">
              <div class="hola-card__header"><h2 class="hola-card__title" id="q-read-title">{{ t.readTitle }}</h2></div>
              <form class="hola-card__body hola-form" @submit.prevent="readBatch">
                <p class="hola-hint">{{ t.readWarning }}</p>
                <div class="hola-form__row">
                  <div class="hola-field">
                    <label class="hola-label" for="q-count">{{ t.readCount }}</label>
                    <input id="q-count" v-model.number="count" class="hola-input" type="number" min="1" step="1" :disabled="reading || live">
                  </div>
                  <div class="hola-field">
                    <label class="hola-label" for="q-wait">{{ t.readWait }}</label>
                    <input id="q-wait" v-model.number="waitSeconds" class="hola-input" type="number" min="1" step="1" :disabled="reading || live" aria-describedby="q-wait-hint">
                  </div>
                </div>
                <p id="q-wait-hint" class="hola-hint">{{ t.readWaitHint }}</p>
                <div class="hola-form__actions q-read__actions">
                  <button v-if="reading" type="button" class="hola-btn" @click="stopReading">{{ t.stop }}</button>
                  <button v-else type="submit" class="hola-btn" :disabled="live">{{ t.read }}</button>
                  <button type="button" class="hola-btn" :class="live ? 'hola-btn--danger' : 'hola-btn--primary'" :disabled="reading" :aria-pressed="live" @click="toggleLive">{{ live ? t.liveStop : t.liveStart }}</button>
                </div>
                <p class="hola-hint">{{ t.liveHint }}</p>
                <p v-if="readError" class="hola-error-text" role="alert">{{ readError }}</p>
                <p v-else-if="readNote" class="hola-hint" role="status">{{ readNote }}</p>
              </form>
            </section>

            <section class="hola-card q-send" aria-labelledby="q-send-title">
              <div class="hola-card__header"><h2 class="hola-card__title" id="q-send-title">{{ t.sendTitle }}</h2></div>
              <form class="hola-card__body hola-form" @submit.prevent="send">
                <div class="q-segmented" role="radiogroup" :aria-label="t.sendMode">
                  <button type="button" role="radio" :aria-checked="mode === 'json'" class="hola-btn hola-btn--sm" :class="{ 'hola-btn--primary': mode === 'json' }" @click="setMode('json')">{{ t.modeJSON }}</button>
                  <button type="button" role="radio" :aria-checked="mode === 'lines'" class="hola-btn hola-btn--sm" :class="{ 'hola-btn--primary': mode === 'lines' }" @click="setMode('lines')">{{ t.modeLines }}</button>
                </div>
                <div class="hola-field" :class="{ 'hola-field--error': sendError }">
                  <label class="hola-label" for="q-message">{{ mode === 'json' ? t.messageLabel : t.messagesLabel }}</label>
                  <textarea id="q-message" v-model="text" class="hola-textarea hola-input--mono" rows="5" spellcheck="false" @keydown="onSendKey" :aria-describedby="sendError ? 'q-send-error' : 'q-send-hint'"></textarea>
                  <p v-if="sendError" id="q-send-error" class="hola-error-text" role="alert">{{ sendError }}</p>
                  <p v-else id="q-send-hint" class="hola-hint">{{ t.sendHint }}</p>
                </div>
                <div class="hola-form__actions">
                  <button type="submit" class="hola-btn hola-btn--primary" :disabled="sending">{{ sending ? t.sending : t.send }}</button>
                </div>
              </form>
            </section>

            <section class="hola-card q-received" aria-labelledby="q-received-title">
              <div class="hola-card__header">
                <h2 class="hola-card__title" id="q-received-title">{{ t.receivedTitle }}</h2>
                <span v-if="live" class="hola-badge hola-badge--success" role="status"><span class="q-dot" aria-hidden="true"></span>{{ t.live }}</span>
                <span class="hola-spacer"></span>
                <span class="hola-muted hola-small">{{ plural(t.receivedCount, received) }}</span>
                <button type="button" class="hola-btn hola-btn--ghost hola-btn--sm" :disabled="!received" @click="clear">{{ t.clear }}</button>
              </div>
              <div class="hola-card__body">
                <p v-if="received > maxMessages" class="hola-hint">{{ fmt(t.receivedCapped, {n: maxMessages}) }}</p>
                <p v-if="!messages.length" class="hola-muted q-received__empty">{{ t.receivedEmpty }}</p>
                <ol v-else class="q-messages" aria-live="polite">
                  <li v-for="m in messages" :key="m.id">
                    <div class="q-messages__meta hola-small hola-muted"><span>#{{ m.id }}</span><span>{{ fmt(t.receivedAt, {time: m.at}) }}</span></div>
                    <pre class="hola-code hola-code--wrap">{{ m.text }}</pre>
                  </li>
                </ol>
              </div>
            </section>

            <section class="hola-card q-clients" aria-labelledby="q-clients-title">
              <div class="hola-card__header"><h2 class="hola-card__title" id="q-clients-title">{{ t.clientsTitle }}</h2></div>
              <div class="hola-card__body">
                <p v-if="!clients.length" class="hola-muted">{{ t.clientsEmpty }}</p>
                <div v-else class="hola-table-wrap">
                  <table class="hola-table hola-table--compact">
                    <thead><tr><th>{{ t.colStart }}</th><th>{{ t.colIP }}</th><th class="is-num">{{ t.colReads }}</th><th class="is-num">{{ t.colWrites }}</th></tr></thead>
                    <tbody>
                      <tr v-for="c in clients" :key="c.id"><td>{{ formatSince(c.start) }}</td><td class="hola-mono">{{ c.IP }}</td><td class="is-num">{{ formatNumber(c.reads) }}</td><td class="is-num">{{ formatNumber(c.writes) }}</td></tr>
                    </tbody>
                  </table>
                </div>
              </div>
            </section>

            <section class="hola-card q-cli" aria-labelledby="q-cli-title">
              <div class="hola-card__header"><h2 class="hola-card__title" id="q-cli-title">{{ t.cliTitle }}</h2></div>
              <div class="hola-card__body hola-stack">
                <p class="hola-small hola-muted">{{ t.cliText }} <a v-if="projectsURL" :href="projectsURL">{{ t.cliProjects }}</a><span v-else>{{ t.cliProjects }}</span>.</p>
                <div class="q-snippet">
                  <pre class="hola-code hola-code--wrap">{{ curlRead }}</pre>
                  <button type="button" class="hola-btn hola-btn--sm" @click="copyText(curlRead)">{{ $root.t.common.copy }}</button>
                </div>
                <div class="q-snippet">
                  <pre class="hola-code hola-code--wrap">{{ curlWrite }}</pre>
                  <button type="button" class="hola-btn hola-btn--sm" @click="copyText(curlWrite)">{{ $root.t.common.copy }}</button>
                </div>
              </div>
            </section>
          </div>
        </template>
      </div>`,
};

const CreateDialog = {
    components: { HDialog },
    setup() {
        const name = ref('');
        const error = ref('');
        const busy = ref(false);
        watch(function () { return state.createOpen; }, function (open) {
            if (open) { name.value = ''; error.value = ''; }
        });
        async function submit() {
            const n = name.value.trim();
            if (!QUEUE_NAME.test(n)) { error.value = T.create.nameInvalid; return; }
            busy.value = true;
            error.value = '';
            try {
                await api('POST', '/v1/queues', { body: JSON.stringify({ name: n }) });
                state.createOpen = false;
                toast(fmt(T.create.done, { name: n }));
                await loadQueues();
                go(queueHash(n));
            } catch (e) {
                error.value = e.code === 'queue_exists' ? T.create.exists : T.create.failed + ': ' + e.message;
            } finally {
                busy.value = false;
            }
        }
        return { t: T.create, state: state, name: name, error: error, busy: busy, submit: submit, close: function () { state.createOpen = false; } };
    },
    template: `
      <HDialog :open="state.createOpen" labelledby="q-create-title" @close="close">
        <h2 class="hola-dialog__title" id="q-create-title">{{ t.title }}</h2>
        <form class="hola-form" @submit.prevent="submit" novalidate>
          <div class="hola-field" :class="{ 'hola-field--error': error }">
            <label class="hola-label" for="q-create-name">{{ t.name }}</label>
            <input id="q-create-name" v-model="name" class="hola-input hola-input--mono" autocomplete="off" spellcheck="false" maxlength="128" :placeholder="t.namePlaceholder" aria-describedby="q-create-hint" autofocus>
            <p v-if="error" class="hola-error-text" role="alert">{{ error }}</p>
            <p v-else id="q-create-hint" class="hola-hint">{{ t.nameHint }}</p>
          </div>
          <div class="hola-form__actions">
            <button type="button" class="hola-btn" @click="close">{{ $root.t.common.cancel }}</button>
            <button type="submit" class="hola-btn hola-btn--primary" :disabled="busy">{{ busy ? t.submitting : t.submit }}</button>
          </div>
        </form>
      </HDialog>`,
};

const RemoveDialog = {
    components: { HDialog },
    setup() {
        const error = ref('');
        const busy = ref(false);
        const open = computed(function () { return !!state.removeTarget; });
        watch(open, function (o) { if (o) error.value = ''; });
        const pending = computed(function () {
            const s = state.stats[state.removeTarget];
            return s && s.len > 0 ? plural(T.remove.pending, s.len) : '';
        });
        async function submit() {
            const name = state.removeTarget;
            busy.value = true;
            error.value = '';
            try {
                await api('DELETE', queuePath(name));
                state.removeTarget = '';
                delete state.stats[name];
                toast(fmt(T.remove.done, { name: name }));
                if (state.route.queue === name) go('#/');
                await loadQueues();
            } catch (e) {
                error.value = T.remove.failed + ': ' + e.message;
            } finally {
                busy.value = false;
            }
        }
        return { t: T.remove, state: state, open: open, error: error, busy: busy, pending: pending, submit: submit, fmt: fmt, close: function () { state.removeTarget = ''; } };
    },
    template: `
      <HDialog :open="open" labelledby="q-remove-title" @close="close">
        <h2 class="hola-dialog__title" id="q-remove-title">{{ t.title }}</h2>
        <p>{{ fmt(t.text, {name: state.removeTarget}) }}</p>
        <p v-if="pending" class="hola-muted">{{ pending }}</p>
        <div v-if="error" class="hola-alert hola-alert--danger" role="alert"><p>{{ error }}</p></div>
        <div class="hola-form__actions">
          <button type="button" class="hola-btn" @click="close" autofocus>{{ $root.t.common.cancel }}</button>
          <button type="button" class="hola-btn hola-btn--danger" :disabled="busy" @click="submit">{{ busy ? t.submitting : t.submit }}</button>
        </div>
      </HDialog>`,
};

const ConnectionDialog = {
    components: { HDialog },
    setup() {
        const form = reactive({ baseURL: '', header: '', value: '' });
        const result = ref('');
        const resultError = ref(false);
        const testing = ref(false);
        watch(function () { return state.connOpen; }, function (open) {
            if (!open) return;
            Object.assign(form, state.connection);
            result.value = '';
        });
        async function test() {
            testing.value = true;
            result.value = '';
            const saved = state.connection;
            state.connection = { baseURL: form.baseURL.trim().replace(/\/+$/, ''), header: form.header.trim(), value: form.value.trim() };
            try {
                const me = await api('GET', '/me');
                const who = (me && me.user && (me.user.nick || me.user.email || me.user.id)) || (me && me.subject) || '?';
                const parts = [fmt(T.conn.testOK, { who: who })];
                if (me && me.project_id) parts.push(fmt(T.conn.testProject, { project: me.project_id }));
                if (me && me.roles && me.roles.length) parts.push(fmt(T.conn.testRoles, { roles: me.roles.join(', ') }));
                result.value = parts.join(' · ');
                resultError.value = false;
            } catch (e) {
                result.value = T.conn.testFailed + ': ' + e.message;
                resultError.value = true;
            } finally {
                state.connection = saved;
                testing.value = false;
            }
        }
        function apply(c) {
            state.connection = saveConnection(c);
            state.connOpen = false;
            state.signedOut = false;
            state.noProject = false;
            toast(T.conn.saved);
            reloadAll();
        }
        return {
            t: T.conn, state: state, form: form, result: result, resultError: resultError, testing: testing, test: test,
            origin: location.origin, fmt: fmt,
            save: function () { apply(form); },
            reset: function () { apply({ baseURL: '', header: '', value: '' }); },
            close: function () { state.connOpen = false; },
        };
    },
    template: `
      <HDialog :open="state.connOpen" labelledby="q-conn-title" @close="close">
        <h2 class="hola-dialog__title" id="q-conn-title">{{ t.title }}</h2>
        <form class="hola-form" @submit.prevent="save">
          <p class="hola-small hola-muted">{{ t.text }}</p>
          <div class="hola-field">
            <label class="hola-label" for="q-conn-url">{{ t.baseURL }}</label>
            <input id="q-conn-url" v-model="form.baseURL" class="hola-input" type="url" :placeholder="origin" aria-describedby="q-conn-url-hint">
            <p id="q-conn-url-hint" class="hola-hint">{{ fmt(t.baseURLHint, {origin}) }}</p>
          </div>
          <div class="hola-form__row">
            <div class="hola-field">
              <label class="hola-label" for="q-conn-header">{{ t.header }}</label>
              <input id="q-conn-header" v-model="form.header" class="hola-input" autocomplete="off" :placeholder="t.headerPlaceholder">
            </div>
            <div class="hola-field">
              <label class="hola-label" for="q-conn-value">{{ t.value }}</label>
              <input id="q-conn-value" v-model="form.value" class="hola-input" type="password" autocomplete="off" :placeholder="t.valuePlaceholder">
            </div>
          </div>
          <p class="hola-hint">{{ t.valueHint }}</p>
          <p v-if="result" :class="resultError ? 'hola-error-text' : 'hola-hint'" role="status">{{ result }}</p>
          <div class="hola-form__actions">
            <button type="button" class="hola-btn hola-btn--ghost" @click="reset">{{ t.reset }}</button>
            <span class="hola-spacer"></span>
            <button type="button" class="hola-btn" :disabled="testing" @click="test">{{ testing ? t.testing : t.test }}</button>
            <button type="submit" class="hola-btn hola-btn--primary">{{ t.save }}</button>
          </div>
        </form>
      </HDialog>`,
};

const App = {
    components: { Gate, QueueList, Home, QueueView, CreateDialog, RemoveDialog, ConnectionDialog },
    setup() {
        const gate = computed(function () {
            if (!state.ready) return 'loading';
            if (customConnection()) return '';
            if (state.signedOut || state.user === null) return 'signin';
            if (state.noProject || (state.shell && !state.project)) return 'noproject';
            return '';
        });
        return { t: T, state: state, gate: gate };
    },
    template: `
      <Gate v-if="gate" :kind="gate" />
      <div v-else class="q-layout" :class="{ 'q-layout--queue': state.route.name === 'queue' }">
        <QueueList />
        <main class="q-main" id="q-main">
          <QueueView v-if="state.route.name === 'queue'" :name="state.route.queue" :key="state.project" />
          <Home v-else />
        </main>
      </div>
      <CreateDialog />
      <RemoveDialog />
      <ConnectionDialog />
      <div class="q-toasts" aria-live="polite">
        <div v-for="n in state.toasts" :key="n.id" class="hola-alert q-toast" :class="n.type === 'error' ? 'hola-alert--danger' : 'hola-alert--success'" :role="n.type === 'error' ? 'alert' : 'status'"><p>{{ n.message }}</p></div>
      </div>`,
};

// ---------------------------------------------------------------------------
// Boot

function syncFromShell() {
    const s = window.holaShell;
    if (!s) return;
    state.shell = true;
    state.embed = !!s.embed;
    state.project = s.project || '';
    // embedded pages have no project list (no name): the console shows it
    state.projectName = s.projectInfo ? s.projectInfo.name || s.projectInfo.id : '';
    // embedded pages get no user from the shell: the API tells (401)
    if (!state.embed) state.user = s.user === undefined ? undefined : s.user;
}

async function reloadAll() {
    state.queues = [];
    state.stats = {};
    state.listLoaded = false;
    await loadQueues();
    // desktop: open the first queue, as the old console did
    if (state.wide && state.route.name === 'home' && state.queues.length) go(queueHash(state.queues[0]), true);
}

document.addEventListener('hola-project-change', function (e) {
    if (!state.ready) return;
    syncFromShell();
    state.noProject = false;
    if (e.detail && e.detail.project !== e.detail.previous) {
        if (state.route.name === 'queue') go('#/', true);
        reloadAll();
    }
});

document.addEventListener('hola-user-change', function () {
    if (!state.ready) return;
    const before = state.user;
    syncFromShell();
    if (before === null && state.user) { state.signedOut = false; reloadAll(); }
});

const app = createApp(App);

(window.holaUILoaded || Promise.resolve(window.HolaUI || null))
    .then(function (ui) { return ui ? ui.ready() : null; })
    .then(function () {
        syncFromShell();
        if (!state.project) state.project = params.get('project') || '';
        if (state.route.name === 'queue' && !/^#\/queues\//.test(location.hash)) go(queueHash(state.route.queue), true);
        state.ready = true;
        app.mount('#app');
        const blocked = !customConnection() && (state.user === null || (state.shell && !state.project));
        if (!blocked) reloadAll();
    });
