(() => {
  const $ = (id) => document.getElementById(id);

  const state = {
    sessions: [],
    currentSessionId: null,
    attachments: [],
    busy: false,
    abortCtrl: null,
    pendingDeleteId: null,
    pendingConfirmId: null,
    theme: localStorage.getItem('goagent_theme') || 'dark',
  };

  function applyTheme(theme) {
    state.theme = theme;
    document.documentElement.setAttribute('data-theme', theme);
    localStorage.setItem('goagent_theme', theme);
  }

  function escapeHtml(text) {
    const div = document.createElement('div');
    div.textContent = text == null ? '' : String(text);
    return div.innerHTML;
  }

  function renderMarkdown(raw) {
    if (!raw) return '';
    const codeBlocks = [];
    let text = String(raw).replace(/\r\n/g, '\n');

    text = text.replace(/```([a-zA-Z0-9_-]*)\n([\s\S]*?)```/g, (_, lang, code) => {
      const idx = codeBlocks.length;
      const safeLang = escapeHtml(lang || 'text');
      const safeCode = escapeHtml(code.replace(/\n$/, ''));
      codeBlocks.push(
        `<pre><div class="code-head"><span>${safeLang}</span><button class="code-copy" type="button" data-copy-idx="${idx}">复制</button></div><code>${safeCode}</code></pre>`
      );
      return `\u0000CODEBLOCK_${idx}\u0000`;
    });

    const lines = text.split('\n');
    const out = [];
    let inUl = false;
    let inOl = false;
    let inTable = false;

    const closeLists = () => {
      if (inUl) { out.push('</ul>'); inUl = false; }
      if (inOl) { out.push('</ol>'); inOl = false; }
    };
    const closeTable = () => {
      if (inTable) { out.push('</tbody></table>'); inTable = false; }
    };

    const inlineFormat = (s) => {
      let h = escapeHtml(s);
      h = h.replace(/`([^`]+)`/g, '<code>$1</code>');
      h = h.replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>');
      h = h.replace(/\*([^*]+)\*/g, '<em>$1</em>');
      h = h.replace(/\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/g, '<a href="$2" target="_blank" rel="noopener">$1</a>');
      return h;
    };

    for (let i = 0; i < lines.length; i++) {
      const line = lines[i];
      const cbMatch = line.match(/^\u0000CODEBLOCK_(\d+)\u0000$/);
      if (cbMatch) {
        closeLists();
        closeTable();
        out.push(codeBlocks[Number(cbMatch[1])]);
        continue;
      }

      if (line.trim().startsWith('|') && line.trim().endsWith('|')) {
        closeLists();
        const cells = line.trim().slice(1, -1).split('|').map((c) => c.trim());
        const nextLine = (lines[i + 1] || '').trim();
        if (!inTable && /^\|?[\s:-]+\|/.test(nextLine)) {
          out.push('<table><thead><tr>' + cells.map((c) => `<th>${inlineFormat(c)}</th>`).join('') + '</tr></thead><tbody>');
          inTable = true;
          i++;
          continue;
        }
        if (inTable) {
          out.push('<tr>' + cells.map((c) => `<td>${inlineFormat(c)}</td>`).join('') + '</tr>');
          continue;
        }
      } else {
        closeTable();
      }

      const hMatch = line.match(/^(#{1,3})\s+(.+)$/);
      if (hMatch) {
        closeLists();
        const lvl = hMatch[1].length;
        out.push(`<h${lvl}>${inlineFormat(hMatch[2])}</h${lvl}>`);
        continue;
      }

      if (line.startsWith('> ')) {
        closeLists();
        out.push(`<blockquote>${inlineFormat(line.slice(2))}</blockquote>`);
        continue;
      }

      const ulMatch = line.match(/^\s*[-*]\s+(.+)$/);
      if (ulMatch) {
        if (inOl) { out.push('</ol>'); inOl = false; }
        if (!inUl) { out.push('<ul>'); inUl = true; }
        out.push(`<li>${inlineFormat(ulMatch[1])}</li>`);
        continue;
      }

      const olMatch = line.match(/^\s*\d+\.\s+(.+)$/);
      if (olMatch) {
        if (inUl) { out.push('</ul>'); inUl = false; }
        if (!inOl) { out.push('<ol>'); inOl = true; }
        out.push(`<li>${inlineFormat(olMatch[1])}</li>`);
        continue;
      }

      closeLists();
      if (line.trim() === '') {
        continue;
      }
      out.push(`<p>${inlineFormat(line)}</p>`);
    }

    closeLists();
    closeTable();

    let html = out.join('');
    html = html.replace(/\u0000CODEBLOCK_(\d+)\u0000/g, (_, idx) => codeBlocks[Number(idx)]);
    return html;
  }

  function openModal(id) { $(id).hidden = false; }
  function closeModal(id) { $(id).hidden = true; }

  document.querySelectorAll('[data-close]').forEach((btn) => {
    btn.addEventListener('click', () => closeModal(btn.getAttribute('data-close')));
  });

  document.querySelectorAll('.modal-overlay').forEach((overlay) => {
    overlay.addEventListener('click', (e) => {
      if (e.target === overlay && overlay.id !== 'confirmToolModal') {
        overlay.hidden = true;
      }
    });
  });

  function scrollToBottom() {
    const el = $('chatScroll');
    el.scrollTop = el.scrollHeight;
  }

  function hideWelcome() {
    const w = $('welcomeScreen');
    if (w) w.style.display = 'none';
  }

  function showWelcome() {
    const w = $('welcomeScreen');
    if (w) w.style.display = '';
  }

  function clearChatMessages() {
    const container = $('chatContainer');
    Array.from(container.children).forEach((child) => {
      if (child.id !== 'welcomeScreen') child.remove();
    });
    showWelcome();
  }

  function appendUserMessage(text, attachments = []) {
    hideWelcome();
    const row = document.createElement('div');
    row.className = 'msg-row user';

    const bubble = document.createElement('div');
    bubble.className = 'msg-bubble';

    if (attachments.length > 0) {
      const tags = document.createElement('div');
      tags.className = 'msg-att-tags';
      attachments.forEach((a) => {
        const tag = document.createElement('span');
        tag.className = 'msg-att-tag';
        tag.textContent = a.name || '附件';
        tags.appendChild(tag);
      });
      bubble.appendChild(tags);
    }

    const txt = document.createElement('div');
    txt.textContent = text;
    bubble.appendChild(txt);
    row.appendChild(bubble);
    $('chatContainer').appendChild(row);
    scrollToBottom();
  }

  function createAssistantTurn() {
    hideWelcome();
    const row = document.createElement('div');
    row.className = 'msg-row assistant';

    const toolWrap = document.createElement('div');
    toolWrap.className = 'tool-cards';
    row.appendChild(toolWrap);

    const bubble = document.createElement('div');
    bubble.className = 'msg-bubble md streaming-cursor';
    row.appendChild(bubble);

    $('chatContainer').appendChild(row);
    scrollToBottom();

    const toolMap = new Map();
    let textBuffer = '';

    return {
      appendText(chunk) {
        textBuffer += chunk;
        bubble.innerHTML = renderMarkdown(textBuffer);
        scrollToBottom();
      },
      setText(full) {
        textBuffer = full || '';
        bubble.innerHTML = renderMarkdown(textBuffer);
        scrollToBottom();
      },
      setError(msg) {
        row.className = 'msg-row error';
        bubble.classList.remove('md', 'streaming-cursor');
        bubble.textContent = msg;
        scrollToBottom();
      },
      finish() {
        bubble.classList.remove('streaming-cursor');
        if (!textBuffer && toolWrap.children.length === 0) {
          row.remove();
        }
      },
      upsertTool(evt) {
        const key = evt.id || evt.name;
        let card = toolMap.get(key);
        if (!card) {
          card = document.createElement('div');
          card.className = 'tool-card';
          card.innerHTML = `
            <div class="tool-card-head">
              <span class="tool-state-dot start"></span>
              <span class="tool-name"></span>
              <span class="tool-phase"></span>
            </div>
            <div class="tool-card-body"></div>
          `;
          card.querySelector('.tool-card-head').addEventListener('click', () => {
            card.classList.toggle('open');
          });
          toolWrap.appendChild(card);
          toolMap.set(key, card);
        }

        const dot = card.querySelector('.tool-state-dot');
        dot.className = 'tool-state-dot ' + (evt.phase || 'start');
        card.querySelector('.tool-name').textContent = evt.name || 'tool';
        const phaseLabels = {
          start: '执行中…',
          confirm: '等待审批',
          denied: '已拒绝',
          done: '完成',
          error: '失败',
        };
        card.querySelector('.tool-phase').textContent = phaseLabels[evt.phase] || evt.phase || '';

        const bodyParts = [];
        if (evt.arguments) {
          bodyParts.push('参数:\n' + formatMaybeJSON(evt.arguments));
        }
        if (evt.detail) {
          bodyParts.push('结果:\n' + evt.detail);
        }
        card.querySelector('.tool-card-body').textContent = bodyParts.join('\n\n');
        scrollToBottom();
      },
    };
  }

  function formatMaybeJSON(s) {
    try {
      return JSON.stringify(JSON.parse(s), null, 2);
    } catch {
      return s;
    }
  }

  $('chatContainer').addEventListener('click', async (e) => {
    const btn = e.target.closest('.code-copy');
    if (!btn) return;
    const pre = btn.closest('pre');
    const code = pre ? pre.querySelector('code') : null;
    if (!code) return;
    try {
      await navigator.clipboard.writeText(code.textContent || '');
      const old = btn.textContent;
      btn.textContent = '已复制';
      setTimeout(() => { btn.textContent = old; }, 1400);
    } catch {
      btn.textContent = '失败';
    }
  });

  async function apiJSON(url, opts = {}) {
    const res = await fetch(url, opts);
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      throw new Error(data.error || `HTTP ${res.status}`);
    }
    return data;
  }

  async function loadMeta() {
    try {
      const meta = await apiJSON('/api/meta');
      $('modeBadge').textContent = meta.mode === 'desktop' ? 'Desktop' : 'Web UI';
      $('modelName').textContent = meta.model || '未配置模型';
      $('workdirHint').textContent = meta.workdir ? `工作区: ${meta.workdir}` : '';
      updateRagBadge(meta.rag);
      updateMetricsBadge(meta.metrics);
    } catch (e) {
      console.warn('loadMeta failed', e);
    }
  }

  function updateRagBadge(rag) {
    if (!rag) return;
    const dot = $('ragDot');
    const txt = $('ragText');
    if (rag.enable) {
      dot.classList.remove('off');
      txt.textContent = `RAG: ${rag.chunks} 片段`;
    } else {
      dot.classList.add('off');
      txt.textContent = 'RAG: 未加载';
    }
  }

  function updateMetricsBadge(m) {
    if (!m) return;
    $('tokenCountMini').textContent = m.total_tokens ? String(m.total_tokens) : '0';
  }

  async function loadTools() {
    try {
      const data = await apiJSON('/api/tools');
      const tools = data.tools || [];
      $('toolCount').textContent = String(tools.length);
      const body = $('toolsModalBody');
      if (tools.length === 0) {
        body.innerHTML = '<p class="modal-desc">暂无已注册工具</p>';
        return;
      }
      body.innerHTML = tools
        .map((t) => `<div class="tool-list-item"><div class="tool-list-name">${escapeHtml(t.name)}</div><div class="tool-list-desc">${escapeHtml(t.description)}</div></div>`)
        .join('');
    } catch (e) {
      console.warn('loadTools failed', e);
    }
  }

  async function loadSessions() {
    try {
      const data = await apiJSON('/api/sessions');
      state.sessions = data.sessions || [];
      state.currentSessionId = data.current || null;
      renderSessions();
    } catch (e) {
      console.warn('loadSessions failed', e);
    }
  }

  function renderSessions() {
    const list = $('sessionList');
    list.innerHTML = '';
    const active = state.sessions.find((s) => s.id === state.currentSessionId);
    $('currentSessionTitle').textContent = active ? active.title : '默认会话';

    state.sessions.forEach((s) => {
      const item = document.createElement('div');
      item.className = 'session-item' + (s.id === state.currentSessionId ? ' active' : '');
      item.innerHTML = `
        <div class="session-info">
          <div class="session-title">${escapeHtml(s.title)}</div>
          <div class="session-sub">${escapeHtml(s.updated_at || '')}</div>
        </div>
        <button class="session-del" type="button" title="删除会话">✕</button>
      `;
      item.addEventListener('click', (e) => {
        if (e.target.closest('.session-del')) return;
        switchSession(s.id);
      });
      item.querySelector('.session-del').addEventListener('click', (e) => {
        e.stopPropagation();
        state.pendingDeleteId = s.id;
        $('deleteModalDesc').textContent = `确定要删除会话「${s.title}」吗？此操作无法撤销。`;
        openModal('deleteModal');
      });
      list.appendChild(item);
    });
  }

  async function loadSessionMessages(id) {
    if (!id) return;
    try {
      const data = await apiJSON(`/api/sessions/${encodeURIComponent(id)}/messages`);
      const msgs = data.messages || [];
      clearChatMessages();
      msgs.forEach((m) => {
        if (m.role === 'user') {
          appendUserMessage(m.content || '', m.attachments || []);
        } else if (m.role === 'assistant' && m.content) {
          const turn = createAssistantTurn();
          turn.setText(m.content);
          turn.finish();
        }
      });
    } catch (e) {
      console.warn('loadSessionMessages failed', e);
    }
  }

  async function switchSession(id) {
    if (state.busy || id === state.currentSessionId) return;
    try {
      await apiJSON('/api/sessions/switch', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ id }),
      });
      state.currentSessionId = id;
      renderSessions();
      await loadSessionMessages(id);
    } catch (e) {
      alert('切换会话失败：' + e.message);
    }
  }

  $('btnNewSession').addEventListener('click', () => {
    if (state.busy) return;
    $('newSessionTitleInput').value = '';
    openModal('newSessionModal');
    setTimeout(() => $('newSessionTitleInput').focus(), 30);
  });

  $('confirmNewSession').addEventListener('click', async () => {
    const title = $('newSessionTitleInput').value.trim() || '新会话';
    try {
      const data = await apiJSON('/api/sessions', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ title }),
      });
      closeModal('newSessionModal');
      state.currentSessionId = data.id;
      clearChatMessages();
      await loadSessions();
    } catch (e) {
      alert('新建会话失败：' + e.message);
    }
  });

  $('confirmDeleteSession').addEventListener('click', async () => {
    const id = state.pendingDeleteId;
    if (!id) return;
    try {
      await apiJSON('/api/sessions', {
        method: 'DELETE',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ id }),
      });
      closeModal('deleteModal');
      state.pendingDeleteId = null;
      if (id === state.currentSessionId) {
        clearChatMessages();
      }
      await loadSessions();
    } catch (e) {
      alert('删除会话失败：' + e.message);
    }
  });

  $('btnOpenRag').addEventListener('click', async () => {
    try {
      const st = await apiJSON('/api/rag/status');
      $('ragDirInput').value = st.dir || '';
    } catch {}
    openModal('ragModal');
  });

  $('confirmRagSave').addEventListener('click', async () => {
    const dir = $('ragDirInput').value.trim();
    const btn = $('confirmRagSave');
    btn.disabled = true;
    btn.textContent = '索引中…';
    try {
      const st = await apiJSON('/api/rag/dir', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ dir }),
      });
      updateRagBadge(st);
      await loadTools();
      closeModal('ragModal');
    } catch (e) {
      alert('知识库加载失败：' + e.message);
    } finally {
      btn.disabled = false;
      btn.textContent = '重新索引';
    }
  });

  $('btnOpenPrompt').addEventListener('click', async () => {
    try {
      const data = await apiJSON('/api/prompt');
      $('promptTextarea').value = data.prompt || '';
    } catch {}
    openModal('promptModal');
  });

  $('confirmPromptSave').addEventListener('click', async () => {
    try {
      await apiJSON('/api/prompt', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ prompt: $('promptTextarea').value }),
      });
      closeModal('promptModal');
    } catch (e) {
      alert('保存提示词失败：' + e.message);
    }
  });

  $('btnOpenTools').addEventListener('click', async () => {
    await loadTools();
    openModal('toolsModal');
  });

  async function refreshMetricsModal() {
    try {
      const m = await apiJSON('/api/metrics');
      updateMetricsBadge(m);
      const toolRows = Object.entries(m.tools || {})
        .map(([name, st]) => {
          const rate = st.calls > 0 ? Math.round((st.success / st.calls) * 100) : 100;
          return `<div class="tool-list-item"><div class="tool-list-name">${escapeHtml(name)}</div><div class="tool-list-desc">调用 ${st.calls} 次 · 成功 ${st.success} · 失败 ${st.failures} · 成功率 ${rate}% · 平均耗时 ${Math.round(st.avg_duration_ms)} ms</div></div>`;
        })
        .join('') || '<p class="modal-hint">暂无工具调用记录</p>';

      $('metricsModalBody').innerHTML = `
        <div class="metrics-grid">
          <div class="metric-box"><div class="metric-label">总请求数</div><div class="metric-val">${m.total_requests}</div></div>
          <div class="metric-box"><div class="metric-label">失败请求</div><div class="metric-val">${m.failed_requests}</div></div>
          <div class="metric-box"><div class="metric-label">平均延迟</div><div class="metric-val">${Math.round(m.avg_latency_ms || 0)} ms</div></div>
          <div class="metric-box"><div class="metric-label">Prompt Tokens</div><div class="metric-val">${m.prompt_tokens}</div></div>
          <div class="metric-box"><div class="metric-label">Completion Tokens</div><div class="metric-val">${m.completion_tokens}</div></div>
          <div class="metric-box"><div class="metric-label">Total Tokens</div><div class="metric-val">${m.total_tokens}</div></div>
        </div>
        <div class="sidebar-section-label" style="padding:10px 0 4px;">工具调用明细</div>
        ${toolRows}
      `;
    } catch (e) {
      $('metricsModalBody').innerHTML = `<p class="modal-desc">获取指标失败：${escapeHtml(e.message)}</p>`;
    }
  }

  $('btnOpenMetrics').addEventListener('click', async () => {
    await refreshMetricsModal();
    openModal('metricsModal');
  });
  $('btnRefreshMetrics').addEventListener('click', refreshMetricsModal);

  $('btnToggleSidebar').addEventListener('click', () => {
    $('sidebar').classList.toggle('collapsed');
  });

  $('btnTheme').addEventListener('click', () => {
    applyTheme(state.theme === 'dark' ? 'light' : 'dark');
  });

  // 附件处理
  function renderAttachments() {
    const strip = $('attachStrip');
    strip.innerHTML = '';
    state.attachments.forEach((att, idx) => {
      const chip = document.createElement('div');
      chip.className = 'attach-chip';
      if (att.mime && att.mime.startsWith('image/')) {
        const img = document.createElement('img');
        img.src = att.base64;
        chip.appendChild(img);
      }
      const span = document.createElement('span');
      span.textContent = att.name;
      chip.appendChild(span);

      const rm = document.createElement('button');
      rm.type = 'button';
      rm.textContent = '×';
      rm.addEventListener('click', () => {
        state.attachments.splice(idx, 1);
        renderAttachments();
      });
      chip.appendChild(rm);
      strip.appendChild(chip);
    });
  }

  $('btnAttach').addEventListener('click', () => $('fileInput').click());
  $('fileInput').addEventListener('change', async (e) => {
    const files = Array.from(e.target.files || []);
    if (!files.length) return;
    const form = new FormData();
    files.forEach((f) => form.append('files', f));
    try {
      const data = await apiJSON('/api/upload', { method: 'POST', body: form });
      (data.files || []).forEach((f) => {
        state.attachments.push({ name: f.name, mime: f.mime, base64: f.url });
      });
      renderAttachments();
    } catch (err) {
      alert('上传失败：' + err.message);
    } finally {
      $('fileInput').value = '';
    }
  });

  // 高风险工具审批回调
  async function submitConfirm(approved) {
    const confirmId = state.pendingConfirmId;
    if (!confirmId) return;
    const reason = $('confirmDenyReason').value.trim();
    closeModal('confirmToolModal');
    state.pendingConfirmId = null;
    try {
      await apiJSON('/api/confirm', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ confirm_id: confirmId, approved, reason }),
      });
    } catch (e) {
      console.warn('confirm failed', e);
    }
  }

  $('btnApproveTool').addEventListener('click', () => submitConfirm(true));
  $('btnDenyTool').addEventListener('click', () => submitConfirm(false));

  function setBusy(busy) {
    state.busy = busy;
    const btn = $('btnSend');
    if (busy) {
      btn.textContent = '停止';
      btn.classList.add('stop');
    } else {
      btn.textContent = '发送';
      btn.classList.remove('stop');
    }
  }

  async function sendMessage(overrideText) {
    if (state.busy) {
      if (state.abortCtrl) state.abortCtrl.abort();
      return;
    }
    const text = (overrideText != null ? overrideText : $('inputBox').value).trim();
    if (!text) return;

    const atts = state.attachments.slice();
    state.attachments = [];
    renderAttachments();
    if (overrideText == null) {
      $('inputBox').value = '';
      autoResizeInput();
    }

    appendUserMessage(text, atts);
    const turn = createAssistantTurn();

    state.abortCtrl = new AbortController();
    setBusy(true);

    try {
      const res = await fetch('/api/chat/stream', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ message: text, attachments: atts }),
        signal: state.abortCtrl.signal,
      });

      if (!res.ok) {
        const errText = await res.text();
        throw new Error(errText || `HTTP ${res.status}`);
      }

      const reader = res.body.getReader();
      const decoder = new TextDecoder('utf-8');
      let buf = '';

      const dispatchEvent = (eventName, dataStr) => {
        if (!dataStr) return;
        let payload = {};
        try { payload = JSON.parse(dataStr); } catch {}
        switch (eventName) {
          case 'chunk':
            if (payload.text) turn.appendText(payload.text);
            break;
          case 'tool':
            turn.upsertTool(payload);
            break;
          case 'confirm':
            state.pendingConfirmId = payload.confirm_id;
            $('confirmToolName').textContent = payload.name || '';
            $('confirmToolArgs').textContent = formatMaybeJSON(payload.arguments || '{}');
            $('confirmDenyReason').value = '';
            openModal('confirmToolModal');
            break;
          case 'metrics':
            updateMetricsBadge(payload);
            break;
          case 'error':
            turn.setError(payload.error || '执行出错');
            break;
          case 'done':
            break;
        }
      };

      while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        buf += decoder.decode(value, { stream: true });
        const blocks = buf.split('\n\n');
        buf = blocks.pop() || '';
        for (const block of blocks) {
          let eventName = 'message';
          const dataLines = [];
          for (const line of block.split('\n')) {
            if (line.startsWith('event:')) {
              eventName = line.slice(6).trim();
            } else if (line.startsWith('data:')) {
              dataLines.push(line.slice(5).trim());
            }
          }
          if (dataLines.length > 0) {
            dispatchEvent(eventName, dataLines.join('\n'));
          }
        }
      }
    } catch (e) {
      if (e.name !== 'AbortError') {
        turn.setError('请求失败：' + e.message);
      }
    } finally {
      turn.finish();
      setBusy(false);
      state.abortCtrl = null;
      loadSessions();
    }
  }

  function autoResizeInput() {
    const el = $('inputBox');
    el.style.height = 'auto';
    el.style.height = Math.min(el.scrollHeight, 180) + 'px';
  }

  $('inputBox').addEventListener('input', autoResizeInput);
  $('inputBox').addEventListener('keydown', (e) => {
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      sendMessage();
    }
  });
  $('btnSend').addEventListener('click', () => sendMessage());

  document.querySelectorAll('.quick-card').forEach((card) => {
    card.addEventListener('click', () => {
      const prompt = card.getAttribute('data-prompt');
      if (prompt) sendMessage(prompt);
    });
  });

  // 启动初始化
  applyTheme(state.theme);
  Promise.all([loadMeta(), loadTools(), loadSessions()]).then(() => {
    if (state.currentSessionId) {
      loadSessionMessages(state.currentSessionId);
    }
  });
})();
