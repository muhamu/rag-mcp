/**
 * pipeline.js — SSE client, file upload handler, document list, chat UI
 */

// ── Utilities ──────────────────────────────────────────────────────────────

function escapeHtml(str) {
  return String(str)
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');
}

function setNavStatus(id, ok) {
  const el = document.getElementById(id);
  if (!el) return;
  el.textContent = ok
    ? (id.includes('pipeline') ? '✓ Pipeline' : '✓ Database')
    : (id.includes('pipeline') ? '✗ Pipeline' : '✗ Database');
  el.className = 'badge ' + (ok ? 'bg-success' : 'bg-danger');
}

// ── On DOM ready ───────────────────────────────────────────────────────────

document.addEventListener('DOMContentLoaded', () => {
  // Reflect server-rendered health state in navbar badges
  if (window.APP) {
    setNavStatus('nav-pipeline-status', window.APP.pipelineOk);
    setNavStatus('nav-database-status', window.APP.databaseOk);
  }

  loadDocuments();
  bindUploadForm();
  bindQueryForm();
  bindClearChat();

  document.getElementById('refresh-docs-btn')?.addEventListener('click', loadDocuments);
});

// ── Document list ──────────────────────────────────────────────────────────

async function loadDocuments() {
  const list    = document.getElementById('doc-list');
  const loading = document.getElementById('doc-list-loading');
  const filter  = document.getElementById('doc-filter');

  if (!list) return;
  if (loading) loading.style.display = 'block';
  list.innerHTML = '';

  try {
    const res  = await fetch('/document/list');
    const data = await res.json();
    const docs = data.documents ?? [];

    if (loading) loading.style.display = 'none';

    // Rebuild filter dropdown
    const currentFilter = filter?.value ?? '';
    if (filter) {
      filter.innerHTML = '<option value="">All documents</option>';
      docs.forEach(d => {
        const opt = document.createElement('option');
        opt.value = d.id;
        opt.textContent = d.name;
        if (d.id === currentFilter) opt.selected = true;
        filter.appendChild(opt);
      });
    }

    if (docs.length === 0) {
      list.innerHTML = '<li class="list-group-item text-muted text-center py-3">No documents yet.</li>';
      return;
    }

    docs.forEach(doc => {
      const statusColor = { complete: 'success', error: 'danger', processing: 'warning' }[doc.status] ?? 'secondary';
      const li = document.createElement('li');
      li.className = 'list-group-item d-flex justify-content-between align-items-start py-2';
      li.innerHTML = `
        <div>
          <div class="fw-semibold" style="font-size:0.9rem">${escapeHtml(doc.name)}</div>
          <small class="text-muted">
            ${doc.chunkCount} chunks · ${doc.pageCount} pages · ${doc.language ?? '?'}
          </small>
        </div>
        <div class="d-flex align-items-center gap-2">
          <span class="badge bg-${statusColor}">${escapeHtml(doc.status)}</span>
          <button class="btn btn-sm btn-outline-danger py-0 px-1 delete-btn"
                  data-id="${escapeHtml(doc.id)}"
                  title="Delete">✕</button>
        </div>`;
      list.appendChild(li);
    });

    // Bind delete buttons
    list.querySelectorAll('.delete-btn').forEach(btn => {
      btn.addEventListener('click', async () => {
        if (!confirm('Delete this document and all its chunks?')) return;
        const id = btn.dataset.id;
        btn.disabled = true;
        await fetch(`/document/${id}`, { method: 'DELETE' });
        loadDocuments();
      });
    });

  } catch (err) {
    if (loading) loading.style.display = 'none';
    list.innerHTML = `<li class="list-group-item text-danger">Error: ${escapeHtml(err.message)}</li>`;
  }
}

// ── Upload form ────────────────────────────────────────────────────────────

function bindUploadForm() {
  const form = document.getElementById('upload-form');
  if (!form) return;

  form.addEventListener('submit', async (e) => {
    e.preventDefault();

    const fileInput = document.getElementById('pdf-file');
    const nameInput = document.getElementById('doc-name');
    const btn       = document.getElementById('upload-btn');
    const logDiv    = document.getElementById('pipeline-log');
    const logBody   = document.getElementById('pipeline-log-body');

    if (!fileInput.files.length) { alert('Please select a PDF file.'); return; }

    const fd = new FormData();
    fd.append('file', fileInput.files[0]);
    fd.append('documentName', nameInput.value.trim());

    // Show log panel
    logBody.textContent = '';
    logDiv.style.display = 'block';
    btn.disabled = true;
    btn.textContent = 'Processing…';

    function appendLog(type, message) {
      const icons = { status: '⚙', tool_call: '🔧', tool_result: '✓', text: '💬', done: '✅', error: '❌' };
      const icon  = icons[type] ?? '•';
      logBody.textContent += `${icon} [${type}] ${message}\n`;
      logBody.scrollTop = logBody.scrollHeight;
    }

    try {
      const response = await fetch('/document/upload', { method: 'POST', body: fd });
      const reader   = response.body.getReader();
      const decoder  = new TextDecoder();
      let   buffer   = '';

      while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        buffer += decoder.decode(value, { stream: true });

        const lines = buffer.split('\n\n');
        buffer = lines.pop(); // keep incomplete chunk

        for (const line of lines) {
          if (!line.startsWith('data: ')) continue;
          try {
            const evt = JSON.parse(line.slice(6));
            appendLog(evt.type, evt.message);
            if (evt.type === 'done') {
              loadDocuments(); // refresh list after ingestion
            }
          } catch { /* skip malformed */ }
        }
      }
    } catch (err) {
      appendLog('error', err.message);
    } finally {
      btn.disabled = false;
      btn.textContent = 'Upload & Process';
      fileInput.value = '';
      nameInput.value = '';
    }
  });
}

// ── Chat / Query form ──────────────────────────────────────────────────────

function bindQueryForm() {
  const form = document.getElementById('query-form');
  if (!form) return;

  form.addEventListener('submit', async (e) => {
    e.preventDefault();

    const input     = document.getElementById('query-input');
    const btn       = document.getElementById('query-btn');
    const thinking  = document.getElementById('query-thinking');
    const messages  = document.getElementById('chat-messages');
    const placeholder = document.getElementById('chat-placeholder');
    const docFilter = document.getElementById('doc-filter');

    const question  = input.value.trim();
    if (!question) return;

    if (placeholder) placeholder.remove();

    // Add user bubble
    appendChatBubble(messages, 'user', question);
    input.value = '';
    btn.disabled = true;
    if (thinking) thinking.style.display = 'block';

    // Add assistant bubble (streaming)
    const assistantEl = appendChatBubble(messages, 'assistant', '');
    const contentEl   = assistantEl.querySelector('.chat-content');
    let   fullText    = '';

    try {
      const payload = { question, documentId: docFilter?.value || null };
      const response = await fetch('/query/ask', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload)
      });

      const reader  = response.body.getReader();
      const decoder = new TextDecoder();
      let   buffer  = '';

      while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        buffer += decoder.decode(value, { stream: true });

        const lines = buffer.split('\n\n');
        buffer = lines.pop();

        for (const line of lines) {
          if (!line.startsWith('data: ')) continue;
          try {
            const evt = JSON.parse(line.slice(6));

            if (evt.type === 'text') {
              fullText += evt.message;
              contentEl.textContent = fullText;
              messages.scrollTop = messages.scrollHeight;
            } else if (evt.type === 'tool_call') {
              showTypingIndicator(contentEl, evt.message);
            } else if (evt.type === 'tool_result') {
              // Clear indicator; actual answer comes in 'text' events
              clearTypingIndicator(contentEl);
            } else if (evt.type === 'error') {
              contentEl.innerHTML = `<span class="text-danger">Error: ${escapeHtml(evt.message)}</span>`;
            }
          } catch { /* skip */ }
        }
      }

      // If we never got text (only tool calls), show placeholder
      if (!fullText) {
        contentEl.innerHTML = '<em class="text-muted">No answer generated.</em>';
      }

    } catch (err) {
      contentEl.innerHTML = `<span class="text-danger">Network error: ${escapeHtml(err.message)}</span>`;
    } finally {
      btn.disabled = false;
      if (thinking) thinking.style.display = 'none';
      messages.scrollTop = messages.scrollHeight;
    }
  });
}

function appendChatBubble(container, role, text) {
  const isUser = role === 'user';
  const wrapper = document.createElement('div');
  wrapper.className = `d-flex ${isUser ? 'justify-content-end' : 'justify-content-start'}`;
  wrapper.innerHTML = `
    <div class="rounded-3 px-3 py-2 ${isUser ? 'bg-primary text-white' : 'bg-white border'}"
         style="max-width:85%;font-size:0.9rem">
      <div class="chat-content" style="white-space:pre-wrap">${escapeHtml(text)}</div>
    </div>`;
  container.appendChild(wrapper);
  container.scrollTop = container.scrollHeight;
  return wrapper;
}

function showTypingIndicator(el, label) {
  el.dataset.savedText = el.textContent;
  el.innerHTML = `<span class="text-muted fst-italic" style="font-size:0.8rem">
    <span class="spinner-border spinner-border-sm me-1"></span>${escapeHtml(label)}
  </span>`;
}

function clearTypingIndicator(el) {
  el.textContent = el.dataset.savedText ?? '';
  delete el.dataset.savedText;
}

function bindClearChat() {
  document.getElementById('clear-chat-btn')?.addEventListener('click', () => {
    const msgs = document.getElementById('chat-messages');
    if (!msgs) return;
    msgs.innerHTML = `<div class="text-muted text-center mt-auto mb-auto" id="chat-placeholder">
      Upload a PDF, then ask questions about it here.
    </div>`;
  });
}
