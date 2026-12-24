// FireZAP API reference page. Loads ./openapi.json and the guides (./guides/<lang>/<name>.md)
// and renders them. Everything inserted in the page is built with createElement and
// textContent: no innerHTML with content from the spec or the guides.
"use strict";

(function () {
  // The same page is also published as a static site (GitHub Pages), where index.html carries
  // <meta name="fz-standalone">: there is no API behind it, so no dashboard link, and the curl
  // examples point to a placeholder address instead of this page's own.
  const STANDALONE = document.querySelector('meta[name="fz-standalone"]') !== null;
  const GUIDES = [
    { id: "01-overview", en: "Overview", pt: "Visão geral" },
    { id: "02-quickstart", en: "Quick start", pt: "Primeiros passos" },
    { id: "03-authentication", en: "Authentication", pt: "Autenticação" },
    { id: "04-webhooks-and-events", en: "Webhooks and events", pt: "Webhooks e eventos" },
    { id: "05-event-monitor", en: "Event monitor", pt: "Monitor de eventos" },
    { id: "06-sending-limits", en: "Sending limits", pt: "Limites de envio" },
    { id: "07-mcp", en: "MCP (AI assistants)", pt: "MCP (assistentes de IA)" },
    { id: "12-labels", en: "Labels (Business)", pt: "Etiquetas (Business)" },
    { id: "13-cloud-api", en: "Cloud API mode", pt: "Modo Cloud API" },
    { id: "14-opt-out-and-send-log", en: "Opt-out and send log", pt: "Descadastro e registro de envios" },
    { id: "15-location-polls-status-profile", en: "Locations, polls, status and profile", pt: "Localização, enquetes, status e perfil" },
    { id: "16-chats-blocking-privacy", en: "Chats, blocking and privacy", pt: "Conversas, bloqueio e privacidade" },
    { id: "08-errors", en: "Errors", pt: "Erros" },
    { id: "09-glossary", en: "Glossary", pt: "Glossário" },
    { id: "10-changelog", en: "Changelog", pt: "Novidades" },
    { id: "11-configuration", en: "Configuration", pt: "Configuração" },
    { id: "17-backup-restore-upgrade", en: "Backup, restore and upgrade", pt: "Backup, restauração e atualização" },
    { id: "18-versions-and-compatibility", en: "Versions and compatibility", pt: "Versões e compatibilidade" },
  ];

  const UI = {
    en: {
      reference: "Reference", menu: "Menu", dashboard: "Dashboard", openapi: "OpenAPI (JSON)", loading: "Loading…",
      loadError: "Could not load the reference. Reload the page.", guides: "Guides", api: "API reference",
      events: "Webhook events", schemas: "Schemas", search: "Search…", parameters: "Parameters",
      requestBody: "Request body", responses: "Responses", example: "Example", schema: "Schema",
      request: "Example request", copy: "Copy", copied: "Copied", required: "required", optional: "optional",
      noBody: "No request body.", bodyOptional: "The body is optional.", noContent: "No content.",
      headers: "Headers", envelope: "Envelope", eventData: "Event data (data)", notFound: "Page not found.",
      authAdmin: "Admin key", authInstance: "Admin or instance key", authAny: "Admin or any instance key", authNone: "No key",
      authHelpAdmin: "Only the admin key (FZ_ADMIN_KEY) is accepted.",
      authHelpInstance: "The admin key, or the key of the instance in the path.",
      authHelpAny: "The admin key or any instance key.", authHelpNone: "No authentication.",
      scopeRead: "Limited keys: read", scopeSend: "Limited keys: send",
      scopeHelpRead: "Also accepts a limited key of the instance with read or send access.",
      scopeHelpSend: "Also accepts a limited key of the instance with send access.",
      endpoints: "endpoints", in: "in", values: "Values", default: "Default", streaming: "Streaming response: use curl -N or fetch() with a reader.",
      prev: "Previous", next: "Next", schemaOf: "Schema", usedAs: "Referenced by", nothing: "Nothing matches.",
      tryIt: "Replace $FZ_ADMIN_KEY / $INSTANCE_KEY with your key.",
      standalone: "Documentation of the latest release. Your own server shows the documentation of its version at /docs/.",
    },
    "pt-BR": {
      reference: "Referência", menu: "Menu", dashboard: "Painel", openapi: "OpenAPI (JSON)", loading: "Carregando…",
      loadError: "Não foi possível carregar a referência. Recarregue a página.", guides: "Guias", api: "Referência da API",
      events: "Eventos de webhook", schemas: "Esquemas", search: "Buscar…", parameters: "Parâmetros",
      requestBody: "Corpo da requisição", responses: "Respostas", example: "Exemplo", schema: "Esquema",
      request: "Exemplo de requisição", copy: "Copiar", copied: "Copiado", required: "obrigatório", optional: "opcional",
      noBody: "Sem corpo na requisição.", bodyOptional: "O corpo é opcional.", noContent: "Sem conteúdo.",
      headers: "Cabeçalhos", envelope: "Envelope", eventData: "Dados do evento (data)", notFound: "Página não encontrada.",
      authAdmin: "Chave de admin", authInstance: "Chave de admin ou da instância", authAny: "Chave de admin ou de qualquer instância", authNone: "Sem chave",
      authHelpAdmin: "Só a chave de admin (FZ_ADMIN_KEY) é aceita.",
      authHelpInstance: "A chave de admin, ou a chave da instância do caminho.",
      authHelpAny: "A chave de admin ou a de qualquer instância.", authHelpNone: "Sem autenticação.",
      scopeRead: "Chaves limitadas: leitura", scopeSend: "Chaves limitadas: envio",
      scopeHelpRead: "Aceita também uma chave limitada da instância com acesso de leitura ou envio.",
      scopeHelpSend: "Aceita também uma chave limitada da instância com acesso de envio.",
      endpoints: "rotas", in: "em", values: "Valores", default: "Padrão", streaming: "Resposta contínua (stream): use curl -N ou fetch() com leitor.",
      prev: "Anterior", next: "Próximo", schemaOf: "Esquema", usedAs: "Usado por", nothing: "Nada encontrado.",
      tryIt: "Troque $FZ_ADMIN_KEY / $INSTANCE_KEY pela sua chave.",
      standalone: "Documentação da versão mais recente. O seu servidor mostra a documentação da versão dele em /docs/.",
    },
  };

  const METHODS = ["get", "post", "put", "patch", "delete"];
  const LANG_KEY = "fz-docs-lang";
  let lang = pickLanguage();
  let spec = null;
  const ops = []; // { id, method, path, op, tag }
  const guideCache = {};

  // ── Small DOM helpers ────────────────────────────────────────────────────
  function el(tag, attrs, ...children) {
    const node = document.createElement(tag);
    if (attrs) {
      for (const [k, v] of Object.entries(attrs)) {
        if (v === undefined || v === null || v === false) continue;
        if (k === "class") node.className = v;
        else if (k === "text") node.textContent = v;
        else if (k.startsWith("on")) node.addEventListener(k.slice(2), v);
        else node.setAttribute(k, v === true ? "" : String(v));
      }
    }
    for (const c of children) append(node, c);
    return node;
  }
  function append(node, c) {
    if (c === undefined || c === null || c === false) return;
    if (Array.isArray(c)) { c.forEach((x) => append(node, x)); return; }
    node.appendChild(typeof c === "string" ? document.createTextNode(c) : c);
  }
  const t = (k) => (UI[lang] && UI[lang][k]) || UI.en[k] || k;

  function pickLanguage() {
    let saved = null;
    try { saved = localStorage.getItem(LANG_KEY); } catch (e) { /* storage blocked */ }
    if (saved === "en" || saved === "pt-BR") return saved;
    return (navigator.language || "").toLowerCase().startsWith("pt") ? "pt-BR" : "en";
  }

  // ── Markdown (a small, safe subset) ──────────────────────────────────────
  // Headings, paragraphs, lists (two levels), fenced code, blockquotes, tables, rules, and inline
  // code, bold, italic and links. Text always goes in as text nodes.
  function safeHref(href) {
    href = href.trim();
    const guide = /^(?:\.\/)?(\d\d-[a-z0-9-]+)\.md(#.*)?$/.exec(href);
    if (guide) return "#/guide/" + guide[1];
    if (/^(https?:|mailto:|#)/i.test(href)) return href;
    if (/^\.\.?\//.test(href) || /^\/[a-z]/i.test(href)) return href; // same site
    return null;
  }

  function inline(text) {
    const out = [];
    const re = /(`+)([^`]|[^`][\s\S]*?[^`])\1|\*\*([^*]+)\*\*|\[([^\]]+)\]\(([^)\s]+)\)|(?<![\w*])\*([^*\s][^*]*?)\*(?![\w*])|(?<![\w_])_([^_\s][^_]*?)_(?![\w_])/g;
    let last = 0;
    let m;
    while ((m = re.exec(text)) !== null) {
      if (m.index > last) out.push(text.slice(last, m.index));
      if (m[1]) out.push(el("code", { text: m[2] }));
      else if (m[3] !== undefined) out.push(el("strong", null, inline(m[3])));
      else if (m[4] !== undefined) {
        const href = safeHref(m[5]);
        if (href) {
          const a = el("a", { href }, inline(m[4]));
          if (/^https?:/i.test(href)) { a.target = "_blank"; a.rel = "noopener noreferrer"; }
          // "#heading" points inside the same guide. The page routes on the hash ("#/guide/…"),
          // so following it would open "not found": scroll to the heading instead.
          if (/^#[^/]/.test(href)) {
            a.addEventListener("click", (e) => {
              const target = document.getElementById(href.slice(1));
              if (target) { e.preventDefault(); target.scrollIntoView(); }
            });
          }
          out.push(a);
        } else out.push(...inline(m[4]));
      } else if (m[6] !== undefined) out.push(el("em", null, inline(m[6])));
      else if (m[7] !== undefined) out.push(el("em", null, inline(m[7])));
      last = re.lastIndex;
    }
    if (last < text.length) out.push(text.slice(last));
    return out;
  }

  function codeBox(code, language) {
    const pre = el("pre", null, el("code", { text: code }));
    const btn = el("button", { class: "copy", type: "button", text: t("copy") });
    btn.addEventListener("click", () => copy(code, btn));
    return el("div", { class: "codebox" }, language ? el("span", { class: "lang", text: language }) : null, btn, pre);
  }

  function copy(text, btn) {
    const done = () => { btn.textContent = t("copied"); setTimeout(() => { btn.textContent = t("copy"); }, 1500); };
    if (navigator.clipboard && window.isSecureContext) {
      navigator.clipboard.writeText(text).then(done, () => fallbackCopy(text, done));
    } else fallbackCopy(text, done);
  }
  function fallbackCopy(text, done) {
    const ta = el("textarea");
    ta.value = text;
    ta.style.position = "fixed"; ta.style.opacity = "0";
    document.body.appendChild(ta);
    ta.select();
    try { document.execCommand("copy"); done(); } catch (e) { /* nothing else to try */ }
    ta.remove();
  }

  function slug(s) {
    return s.toLowerCase().normalize("NFD").replace(/[\u0300-\u036f]/g, "").replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");
  }

  function markdown(src) {
    const lines = src.replace(/\r\n?/g, "\n").split("\n");
    const out = [];
    let i = 0;
    const isTableRow = (l) => /^\s*\|.*\|\s*$/.test(l);
    const isBlockStart = (l) => /^(#{1,4}\s|```|>\s?|\s*([-*]|\d+\.)\s+|---+\s*$)/.test(l) || isTableRow(l);
    const cells = (l) => l.trim().replace(/^\||\|$/g, "").split(/(?<!\\)\|/).map((c) => c.trim().replace(/\\\|/g, "|"));
    while (i < lines.length) {
      const line = lines[i];
      if (/^\s*$/.test(line)) { i++; continue; }
      let m;
      if ((m = /^```\s*([\w.+-]*)\s*$/.exec(line))) {
        const buf = [];
        i++;
        while (i < lines.length && !/^```\s*$/.test(lines[i])) buf.push(lines[i++]);
        i++;
        out.push(codeBox(buf.join("\n"), m[1]));
        continue;
      }
      if ((m = /^(#{1,4})\s+(.*)$/.exec(line))) {
        const h = el("h" + m[1].length, { id: slug(m[2]) }, inline(m[2]));
        out.push(h);
        i++;
        continue;
      }
      if (/^---+\s*$/.test(line)) { out.push(el("hr")); i++; continue; }
      if (/^>\s?/.test(line)) {
        const buf = [];
        while (i < lines.length && /^>\s?/.test(lines[i])) buf.push(lines[i++].replace(/^>\s?/, ""));
        out.push(el("blockquote", null, markdown(buf.join("\n"))));
        continue;
      }
      if (isTableRow(line) && i + 1 < lines.length && /^\s*\|?\s*:?-{2,}/.test(lines[i + 1])) {
        const head = cells(line);
        i += 2;
        const rows = [];
        while (i < lines.length && isTableRow(lines[i])) rows.push(cells(lines[i++]));
        out.push(el("table", null,
          el("thead", null, el("tr", null, head.map((c) => el("th", null, inline(c))))),
          el("tbody", null, rows.map((r) => el("tr", null, r.map((c) => el("td", null, inline(c))))))));
        continue;
      }
      if (/^\s*([-*]|\d+\.)\s+/.test(line)) {
        out.push(list(lines, i, (n) => { i = n; }));
        continue;
      }
      const buf = [line];
      i++;
      while (i < lines.length && !/^\s*$/.test(lines[i]) && !isBlockStart(lines[i])) buf.push(lines[i++]);
      out.push(el("p", null, inline(buf.join(" "))));
    }
    return out;
  }

  // list reads a list starting at lines[start]; nested items are indented by two or more spaces.
  function list(lines, start, setNext) {
    const first = /^(\s*)([-*]|\d+\.)\s+/.exec(lines[start]);
    const indent = first[1].length;
    const ordered = /\d/.test(first[2]);
    const root = el(ordered ? "ol" : "ul");
    let i = start;
    let item = null;
    while (i < lines.length) {
      const line = lines[i];
      if (/^\s*$/.test(line)) {
        // A blank line ends the list unless the next line continues it.
        if (i + 1 < lines.length && /^\s*([-*]|\d+\.)\s+/.test(lines[i + 1]) && /^(\s*)/.exec(lines[i + 1])[1].length >= indent) { i++; continue; }
        break;
      }
      const m = /^(\s*)([-*]|\d+\.)\s+(.*)$/.exec(line);
      if (m && m[1].length === indent) {
        item = el("li", null, inline(m[3]));
        root.appendChild(item);
        i++;
      } else if (m && m[1].length > indent && item) {
        item.appendChild(list(lines, i, (n) => { i = n; }));
      } else if (!m && /^\s+/.test(line) && item) {
        item.appendChild(document.createTextNode(" "));
        append(item, inline(line.trim()));
        i++;
      } else break;
    }
    setNext(i);
    return root;
  }

  // ── Spec helpers ─────────────────────────────────────────────────────────
  function resolve(obj) {
    let guard = 0;
    while (obj && obj.$ref && guard++ < 10) {
      const parts = obj.$ref.replace(/^#\//, "").split("/");
      obj = parts.reduce((o, p) => (o ? o[p] : undefined), spec);
    }
    return obj || {};
  }
  const refName = (s) => (s && s.$ref ? s.$ref.split("/").pop() : null);

  function typeLabel(s) {
    if (!s) return "";
    if (s.$ref) return refName(s);
    if (s.oneOf) return s.oneOf.map(typeLabel).join(" | ");
    if (s.allOf) return s.allOf.map(typeLabel).filter(Boolean).join(" + ");
    if (s.const !== undefined) return JSON.stringify(s.const);
    let ty = Array.isArray(s.type) ? s.type.join(" | ") : s.type || "";
    if (ty === "array") ty = "array<" + (typeLabel(s.items) || "any") + ">";
    if (s.format && s.format !== "binary") ty += " (" + s.format + ")";
    return ty;
  }

  // flatten merges allOf parts into one object schema.
  function flatten(s) {
    s = resolve(s);
    if (!s.allOf) return s;
    const outS = { type: "object", properties: {}, required: [], description: s.description };
    for (const part of s.allOf) {
      const p = flatten(part);
      Object.assign(outS.properties, p.properties || {});
      outS.required.push(...(p.required || []));
      if (!outS.description && p.description) outS.description = p.description;
    }
    return outS;
  }

  function example(s, depth, seen) {
    depth = depth || 0;
    seen = seen || new Set();
    if (!s || depth > 6) return null;
    const name = refName(s);
    if (name) {
      if (seen.has(name)) return {};
      seen = new Set(seen).add(name);
    }
    s = flatten(s);
    if (s.example !== undefined) return s.example;
    if (s.const !== undefined) return s.const;
    if (s.enum) return s.enum[0];
    if (s.oneOf) return example(s.oneOf[0], depth + 1, seen);
    const ty = Array.isArray(s.type) ? s.type[0] : s.type;
    switch (ty) {
      case "object": {
        const o = {};
        for (const [k, v] of Object.entries(s.properties || {})) o[k] = example(v, depth + 1, seen);
        return o;
      }
      case "array": return [example(s.items, depth + 1, seen)];
      case "integer": case "number": return 0;
      case "boolean": return true;
      case "string": return s.format === "date-time" ? "2026-12-22T14:03:10Z" : "string";
      default: return s.properties ? example({ ...s, type: "object" }, depth, seen) : null;
    }
  }

  function constraints(s) {
    const parts = [];
    const add = (label, v) => parts.push(label + " " + v);
    if (s.minLength !== undefined) add("minLength", s.minLength);
    if (s.maxLength !== undefined) add("maxLength", s.maxLength);
    if (s.minimum !== undefined) add("min", s.minimum);
    if (s.maximum !== undefined) add("max", s.maximum);
    if (s.minItems !== undefined) add("minItems", s.minItems);
    if (s.maxItems !== undefined) add("maxItems", s.maxItems);
    if (s.pattern) add("pattern", s.pattern);
    return parts;
  }

  // fields renders the properties of an object schema, with nested objects folded.
  function fields(schema, depth, seen) {
    depth = depth || 0;
    seen = seen || new Set();
    const s = flatten(schema);
    const props = s.properties || {};
    const required = new Set(s.required || []);
    const box = el("div", { class: "fields" });
    const keys = Object.keys(props);
    if (!keys.length) {
      box.appendChild(el("div", { class: "field" }, field(null, schema, false, depth, seen)));
      return box;
    }
    for (const k of keys) box.appendChild(el("div", { class: "field" }, field(k, props[k], required.has(k), depth, seen)));
    return box;
  }

  function field(name, prop, isRequired, depth, seen) {
    const nodes = [];
    const r = resolve(prop);
    const ref = refName(prop) || (prop.items && refName(prop.items));
    nodes.push(el("div", { class: "field-head" },
      name ? el("span", { class: "field-name", text: name }) : null,
      el("span", { class: "field-type" }, ref ? el("a", { href: "#/schema/" + encodeURIComponent(ref), text: typeLabel(prop) }) : typeLabel(prop)),
      isRequired ? el("span", { class: "req", text: t("required") }) : null));
    const desc = prop.description || r.description;
    if (desc) nodes.push(el("div", { class: "field-desc" }, markdown(desc)));
    const meta = [];
    const enumOf = r.enum || (r.items && resolve(r.items).enum);
    if (enumOf) meta.push(t("values") + ": ", ...enumOf.flatMap((v, idx) => [idx ? ", " : "", el("code", { text: String(v) })]));
    if (r.default !== undefined) meta.push((meta.length ? " · " : "") + t("default") + ": ", el("code", { text: String(r.default) }));
    const c = constraints(r);
    if (c.length) meta.push((meta.length ? " · " : "") + c.join(" · "));
    if (meta.length) nodes.push(el("div", { class: "field-meta" }, meta));
    // Nested objects (directly or as array items) unfold on demand.
    const inner = r.type === "array" ? r.items : prop;
    const innerName = refName(inner);
    const innerS = inner ? flatten(inner) : null;
    if (innerS && innerS.properties && depth < 5 && !(innerName && seen.has(innerName))) {
      const next = new Set(seen);
      if (innerName) next.add(innerName);
      const d = el("details", { class: "nested" }, el("summary", { text: (innerName || "object") + " — " + Object.keys(innerS.properties).length + " fields" }));
      d.addEventListener("toggle", function once() {
        if (d.open && d.childNodes.length === 1) d.appendChild(fields(inner, depth + 1, next));
      });
      nodes.push(d);
    }
    if (r.oneOf) {
      nodes.push(el("div", { class: "field-meta" }, r.oneOf.map((o, idx) => [idx ? " | " : "", el("code", { text: typeLabel(o) + (o.enum ? " " + o.enum.map((v) => JSON.stringify(v)).join(",") : "") })])));
    }
    return nodes;
  }

  function authBadge(auth) {
    const key = { admin: "Admin", instance: "Instance", any: "Any", none: "None" }[auth] || "Instance";
    return el("span", { class: "auth " + (auth || "instance"), title: t("authHelp" + key), text: t("auth" + key) });
  }

  // scopeBadge says when a limited key is accepted too (x-scope read or send).
  function scopeBadge(scope) {
    const key = { read: "Read", send: "Send" }[scope];
    return key ? el("span", { class: "auth scope", title: t("scopeHelp" + key), text: t("scope" + key) }) : null;
  }

  // ── curl ─────────────────────────────────────────────────────────────────
  function shellQuote(s) { return "'" + s.replace(/'/g, "'\\''") + "'"; }

  function curlFor(entry) {
    const { method, path, op } = entry;
    let url = path;
    const query = [];
    for (const p of (op.parameters || []).map(resolve)) {
      if (p.in === "path") {
        const v = p.example !== undefined ? p.example : (p.schema && p.schema.example) || p.name;
        url = url.replace("{" + p.name + "}", encodeURIComponent(String(v)).replace(/%40/g, "@"));
      } else if (p.in === "query" && p.required) {
        query.push(p.name + "=" + encodeURIComponent(String(p.example !== undefined ? p.example : "")));
      }
    }
    const full = (STANDALONE ? "https://your-server" : location.origin) + url + (query.length ? "?" + query.join("&") : "");
    const lines = [];
    const flags = op["x-streaming"] ? "curl -N" : "curl";
    lines.push(flags + (method !== "get" ? " -X " + method.toUpperCase() : "") + " " + shellQuote(full));
    if (op["x-auth"] === "admin") lines.push('-H "Authorization: Bearer $FZ_ADMIN_KEY"');
    else if (op["x-auth"] === "instance" || op["x-auth"] === "any") lines.push('-H "Authorization: Bearer $INSTANCE_KEY"');
    const rb = op.requestBody ? resolve(op.requestBody) : null;
    if (rb && rb.content) {
      const [type, media] = Object.entries(rb.content)[0];
      const ex = media.example !== undefined ? media.example : example(media.schema);
      lines.push('-H "Content-Type: ' + type + '"');
      lines.push("-d " + shellQuote(JSON.stringify(ex)));
    }
    const ok = op.responses && (op.responses["200"] || op.responses["201"]);
    if (ok && resolve(ok).content && resolve(ok).content["application/octet-stream"]) lines.push("-o file");
    return lines.join(" \\\n  ");
  }

  // ── Navigation ───────────────────────────────────────────────────────────
  function guideTitle(g) { return lang === "pt-BR" ? g.pt : g.en; }

  function buildNav(filter) {
    const nav = document.getElementById("nav");
    nav.replaceChildren();
    const q = (filter || "").trim().toLowerCase();
    const match = (...xs) => !q || xs.some((x) => x && String(x).toLowerCase().includes(q));
    let shown = 0;

    const guides = GUIDES.filter((g) => match(g.en, g.pt, g.id));
    if (guides.length) {
      shown += guides.length;
      nav.appendChild(el("div", { class: "nav-group" }, el("h3", { text: t("guides") }),
        el("ul", { class: "nav-list" }, guides.map((g) => el("li", null, el("a", { href: "#/guide/" + g.id, "data-route": "guide/" + g.id }, el("span", { class: "label", text: guideTitle(g) })))))));
    }
    if (spec) {
      const groups = el("div", { class: "nav-group" }, el("h3", { text: t("api") }));
      let any = false;
      for (const tag of spec.tags || []) {
        const list = ops.filter((o) => o.tag === tag.name && match(o.path, o.op.summary, o.method, tag.name));
        if (!list.length) continue;
        any = true;
        shown += list.length;
        groups.appendChild(el("div", { class: "nav-tag" },
          el("ul", { class: "nav-list" },
            el("li", null, el("a", { href: "#/tag/" + encodeURIComponent(tag.name), "data-route": "tag/" + tag.name }, el("span", { class: "label", text: tag.name }))),
            el("li", { class: "nav-ops" }, el("ul", { class: "nav-list" }, list.map((o) => el("li", null,
              el("a", { href: "#/op/" + o.id, "data-route": "op/" + o.id, title: o.method.toUpperCase() + " " + o.path },
                el("span", { class: "method " + o.method, text: o.method }), el("span", { class: "label", text: o.op.summary })))))))));
      }
      if (any) nav.appendChild(groups);
      const evs = Object.keys(spec.webhooks || {}).filter((n) => match(n, "webhook", "event"));
      if (evs.length) {
        shown += evs.length;
        nav.appendChild(el("div", { class: "nav-group" }, el("h3", { text: t("events") }),
          el("ul", { class: "nav-list" }, evs.map((n) => el("li", null, el("a", { href: "#/event/" + encodeURIComponent(n), "data-route": "event/" + n },
            el("span", { class: "method event", text: "event" }), el("span", { class: "label mono", text: n })))))));
      }
      const schemas = Object.keys(spec.components.schemas).filter((n) => match(n));
      if (schemas.length) {
        shown += schemas.length;
        const d = el("details", { open: q ? true : undefined }, el("summary", { class: "small muted", text: t("schemas") + " (" + schemas.length + ")" }),
          el("ul", { class: "nav-list" }, schemas.map((n) => el("li", null, el("a", { href: "#/schema/" + encodeURIComponent(n), "data-route": "schema/" + n }, el("span", { class: "label mono", text: n }))))));
        nav.appendChild(el("div", { class: "nav-group" }, el("h3", { text: t("schemas") }), d));
      }
    }
    if (!shown) nav.appendChild(el("p", { class: "muted small", text: t("nothing") }));
    markActive();
  }

  function currentRoute() {
    const h = decodeURIComponent(location.hash.replace(/^#\/?/, ""));
    return h || "guide/01-overview";
  }

  function markActive() {
    const route = currentRoute();
    document.querySelectorAll("#nav a[data-route]").forEach((a) => {
      const on = a.getAttribute("data-route") === route;
      a.classList.toggle("active", on);
      if (on) a.setAttribute("aria-current", "page"); else a.removeAttribute("aria-current");
    });
  }

  // ── Pages ────────────────────────────────────────────────────────────────
  async function render() {
    const main = document.getElementById("content");
    const route = currentRoute();
    const slash = route.indexOf("/");
    const kind = slash < 0 ? route : route.slice(0, slash);
    const arg = slash < 0 ? "" : route.slice(slash + 1);
    let page;
    try {
      if (kind === "guide") page = await guidePage(arg);
      else if (!spec) page = [el("p", { class: "muted", text: t("loading") })];
      else if (kind === "op") page = opPage(arg);
      else if (kind === "tag") page = tagPage(arg);
      else if (kind === "event") page = eventPage(arg);
      else if (kind === "schema") page = schemaPage(arg);
    } catch (e) {
      page = [el("p", { class: "muted", text: t("loadError") })];
    }
    if (!page) page = [el("h1", { text: t("notFound") })];
    main.replaceChildren(el("article", { class: "doc" }, page));
    markActive();
    document.body.classList.remove("nav-open");
    document.getElementById("menu").setAttribute("aria-expanded", "false");
    window.scrollTo(0, 0);
    const h1 = main.querySelector("h1");
    document.title = (h1 ? h1.textContent + " — " : "") + "FireZAP API";
  }

  async function guidePage(id) {
    const idx = GUIDES.findIndex((g) => g.id === id);
    if (idx < 0) return null;
    const key = lang + "/" + id;
    if (!(key in guideCache)) {
      const r = await fetch("guides/" + lang + "/" + id + ".md", { cache: "no-cache" });
      if (!r.ok) throw new Error("guide " + r.status);
      guideCache[key] = await r.text();
    }
    const prev = GUIDES[idx - 1], next = GUIDES[idx + 1];
    return [markdown(guideCache[key]), el("nav", { class: "pager" },
      prev ? el("a", { href: "#/guide/" + prev.id, text: "← " + guideTitle(prev) }) : el("span"),
      next ? el("a", { href: "#/guide/" + next.id, text: guideTitle(next) + " →" }) : el("span"))];
  }

  function tagPage(name) {
    const tag = (spec.tags || []).find((x) => x.name === name);
    if (!tag) return null;
    const list = ops.filter((o) => o.tag === name);
    return [el("h1", { text: tag.name }), tag.description ? markdown(tag.description) : null,
      el("ul", { class: "op-list" }, list.map((o) => el("li", null, el("a", { href: "#/op/" + o.id },
        el("span", { class: "method " + o.method, text: o.method }), el("span", { class: "op-path", text: o.path }), el("span", { class: "summary", text: o.op.summary })))))];
  }

  function paramsBlock(params) {
    const list = (params || []).map(resolve);
    if (!list.length) return null;
    const box = el("div", { class: "fields" });
    for (const p of list) {
      const s = p.schema || {};
      box.appendChild(el("div", { class: "field" },
        el("div", { class: "field-head" },
          el("span", { class: "field-name", text: p.name }),
          el("span", { class: "field-type", text: typeLabel(s) + " · " + t("in") + " " + p.in }),
          p.required ? el("span", { class: "req", text: t("required") }) : null),
        p.description ? el("div", { class: "field-desc" }, markdown(p.description)) : null,
        p.example !== undefined ? el("div", { class: "field-meta" }, t("example") + ": ", el("code", { text: String(p.example) })) : null,
        s.enum ? el("div", { class: "field-meta" }, t("values") + ": ", s.enum.flatMap((v, i) => [i ? ", " : "", el("code", { text: String(v) })])) : null,
        s.default !== undefined ? el("div", { class: "field-meta" }, t("default") + ": ", el("code", { text: String(s.default) })) : null));
    }
    return [el("h2", { text: t("parameters") }), box];
  }

  function mediaBlock(content) {
    const nodes = [];
    for (const [type, media] of Object.entries(content || {})) {
      nodes.push(el("p", { class: "small muted" }, el("code", { text: type })));
      const s = media.schema || {};
      const name = refName(s);
      const isJSON = type.includes("json");
      if (isJSON) {
        if (name) nodes.push(el("p", { class: "small" }, t("schemaOf") + ": ", el("a", { href: "#/schema/" + encodeURIComponent(name), text: name })));
        const flat = flatten(s);
        if (flat.properties) nodes.push(fields(s));
        const ex = media.example !== undefined ? media.example : example(s);
        if (ex !== null && ex !== undefined) nodes.push(el("h4", { text: t("example") }), codeBox(JSON.stringify(ex, null, 2), "json"));
      } else if (media.example !== undefined) {
        nodes.push(codeBox(String(media.example), type.split("/").pop()));
      } else if (s.description || s.format) {
        nodes.push(el("p", { class: "small muted", text: typeLabel(s) }));
      }
    }
    return nodes;
  }

  function opPage(id) {
    const entry = ops.find((o) => o.id === id);
    if (!entry) return null;
    const { method, path, op } = entry;
    const nodes = [
      el("p", { class: "tagline" }, el("a", { href: "#/tag/" + encodeURIComponent(entry.tag), text: entry.tag })),
      el("h1", { text: op.summary }),
      el("div", { class: "op-head" }, el("span", { class: "method " + method, text: method }), el("span", { class: "op-path", text: path }), authBadge(op["x-auth"]), scopeBadge(op["x-scope"])),
    ];
    if (op.description) nodes.push(markdown(op.description));
    if (op["x-streaming"]) nodes.push(el("blockquote", null, el("p", { text: t("streaming") })));
    nodes.push(el("h2", { text: t("request") }), codeBox(curlFor(entry), "curl"));
    if (op["x-auth"] !== "none") nodes.push(el("p", { class: "small muted", text: t("tryIt") }));
    nodes.push(paramsBlock(op.parameters));
    const rb = op.requestBody ? resolve(op.requestBody) : null;
    nodes.push(el("h2", { text: t("requestBody") }));
    if (rb) {
      if (rb.description) nodes.push(markdown(rb.description));
      if (!rb.required) nodes.push(el("p", { class: "small muted", text: t("bodyOptional") }));
      nodes.push(mediaBlock(rb.content));
    } else nodes.push(el("p", { class: "muted", text: t("noBody") }));

    nodes.push(el("h2", { text: t("responses") }));
    for (const [code, raw] of Object.entries(op.responses || {})) {
      const r = resolve(raw);
      const cls = "code c" + code[0];
      const block = el("div", { class: "resp card" }, el("div", { class: "resp-head" }, el("span", { class: cls, text: code }), el("span", null, inline(r.description || ""))));
      if (r.headers) {
        block.appendChild(el("p", { class: "small" }, t("headers") + ": ", Object.entries(r.headers).flatMap(([h, v], i) => [i ? ", " : "", el("code", { text: h }), " — ", v.description || ""])));
      }
      if (r.content) {
        if (code.startsWith("2")) append(block, mediaBlock(r.content));
        else {
          const media = Object.values(r.content)[0];
          const ex = media.example !== undefined ? media.example : example(media.schema);
          append(block, codeBox(JSON.stringify(ex, null, 2), "json"));
        }
      } else if (code !== "204") block.appendChild(el("p", { class: "small muted", text: t("noContent") }));
      nodes.push(block);
    }
    const idx = ops.indexOf(entry);
    const prev = ops[idx - 1], next = ops[idx + 1];
    nodes.push(el("nav", { class: "pager" },
      prev ? el("a", { href: "#/op/" + prev.id, text: "← " + prev.op.summary }) : el("span"),
      next ? el("a", { href: "#/op/" + next.id, text: next.op.summary + " →" }) : el("span")));
    return nodes;
  }

  function eventPage(name) {
    const w = spec.webhooks && spec.webhooks[name] && spec.webhooks[name].post;
    if (!w) return null;
    const media = w.requestBody.content["application/json"];
    const dataName = w["x-data-schema"];
    return [
      el("p", { class: "tagline", text: t("events") }),
      el("h1", { class: "mono", text: name }),
      markdown(w.description || ""),
      el("h2", { text: t("example") }), codeBox(JSON.stringify(media.example, null, 2), "json"),
      el("h2", { text: t("envelope") }), fields(spec.components.schemas.Event),
      el("h2", null, t("eventData") + " — ", el("a", { href: "#/schema/" + encodeURIComponent(dataName), text: dataName })),
      fields({ $ref: "#/components/schemas/" + dataName }),
    ];
  }

  function schemaPage(name) {
    const s = spec.components.schemas[name];
    if (!s) return null;
    const users = ops.filter((o) => JSON.stringify(o.op).includes('"#/components/schemas/' + name + '"'));
    const nodes = [el("p", { class: "tagline", text: t("schemas") }), el("h1", { class: "mono", text: name })];
    if (s.description) nodes.push(markdown(s.description));
    // A schema without properties (a string with an enum, say) would repeat its description below.
    nodes.push(fields(s.properties ? s : { ...s, description: undefined }));
    const ex = example({ $ref: "#/components/schemas/" + name });
    if (ex !== null) nodes.push(el("h2", { text: t("example") }), codeBox(JSON.stringify(ex, null, 2), "json"));
    if (users.length) {
      nodes.push(el("h2", { text: t("usedAs") }), el("ul", { class: "op-list" }, users.map((o) => el("li", null, el("a", { href: "#/op/" + o.id },
        el("span", { class: "method " + o.method, text: o.method }), el("span", { class: "op-path", text: o.path }), el("span", { class: "summary", text: o.op.summary }))))));
    }
    return nodes;
  }

  // ── Start ────────────────────────────────────────────────────────────────
  function applyLanguage() {
    document.documentElement.lang = lang;
    document.querySelectorAll("[data-i18n]").forEach((n) => { n.textContent = t(n.getAttribute("data-i18n")); });
    const search = document.getElementById("search");
    search.placeholder = t("search");
    search.setAttribute("aria-label", t("search"));
    document.getElementById("lang").value = lang;
  }

  function indexOps() {
    ops.length = 0;
    const order = (spec.tags || []).map((x) => x.name);
    for (const [path, item] of Object.entries(spec.paths)) {
      for (const method of METHODS) {
        const op = item[method];
        if (!op) continue;
        ops.push({ id: op.operationId || method + path, method, path, op, tag: (op.tags || ["Other"])[0] });
      }
    }
    ops.sort((a, b) => order.indexOf(a.tag) - order.indexOf(b.tag));
  }

  document.addEventListener("DOMContentLoaded", async () => {
    if (STANDALONE) {
      document.getElementById("dashboard-link").remove();
      document.getElementById("sidebar").prepend(el("p", { class: "muted small standalone-note", "data-i18n": "standalone" }));
    }
    applyLanguage();
    document.getElementById("lang").addEventListener("change", (e) => {
      lang = e.target.value === "pt-BR" ? "pt-BR" : "en";
      try { localStorage.setItem(LANG_KEY, lang); } catch (err) { /* storage blocked */ }
      applyLanguage();
      buildNav(document.getElementById("search").value);
      render();
    });
    document.getElementById("search").addEventListener("input", (e) => buildNav(e.target.value));
    document.getElementById("menu").addEventListener("click", () => {
      const open = document.body.classList.toggle("nav-open");
      document.getElementById("menu").setAttribute("aria-expanded", open ? "true" : "false");
    });
    window.addEventListener("hashchange", render);
    buildNav("");
    render();
    try {
      const r = await fetch("openapi.json", { cache: "no-cache" });
      if (!r.ok) throw new Error("openapi.json " + r.status);
      spec = await r.json();
      indexOps();
      document.getElementById("version").textContent = "v" + spec.info.version;
      buildNav(document.getElementById("search").value);
      if (!currentRoute().startsWith("guide/")) render();
    } catch (e) {
      document.getElementById("content").replaceChildren(el("p", { class: "muted", text: t("loadError") }));
    }
  });
})();
