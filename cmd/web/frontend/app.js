const input = document.getElementById('input');
const send = document.getElementById('send');
const chat = document.getElementById('chat');
const empty = chat.querySelector('.empty');
const toolsEl = document.getElementById('send').parentElement;
const toolsList = document.getElementById('tools');
const sessionsEl = document.getElementById('sessions');
const btnNew = document.getElementById('btnNew');
const btnDel = document.getElementById('btnDel');
const btnRag = document.getElementById('btnRag');
const ragStatusEl = document.getElementById('ragStatus');
const ragModal = document.getElementById('ragModal');
const ragDirInput = document.getElementById('ragDirInput');
const btnRagCancel = document.getElementById('btnRagCancel');
const btnRagSave = document.getElementById('btnRagSave');
const btnPrompt = document.getElementById('btnPrompt');
const promptModal = document.getElementById('promptModal');
const promptInput = document.getElementById('promptInput');
const btnPromptCancel = document.getElementById('btnPromptCancel');
const btnPromptSave = document.getElementById('btnPromptSave');
const btnAttach = document.getElementById('btnAttach');
const fileInput = document.getElementById('fileInput');
const attachList = document.getElementById('attachList');

let busy = false;
let currentSessionId = null;
let attachments = []; // {name, mime, url}

function escapeHtml(text) {
  const div = document.createElement('div');
  div.textContent = text;
  return div.innerHTML;
}

function renderAttachments() {
  attachList.innerHTML = '';
  attachments.forEach((att, i) => {
    const div = document.createElement('div');
    div.className = 'attach-item';
    let imgHtml = '';
    if (att.mime && att.mime.startsWith('image/')) {
      imgHtml = '<img src="' + escapeHtml(att.url) + '" alt="">';
    } else {
      imgHtml = '📄';
    }
    div.innerHTML = imgHtml +
      '<span class="name">' + escapeHtml(att.name) + '</span>' +
      '<span class="remove" data-index="' + i + '">×</span>';
    div.querySelector('.remove').addEventListener('click', () => {
      attachments.splice(i, 1);
      renderAttachments();
    });
    attachList.appendChild(div);
  });
}

async function uploadFiles() {
  const files = fileInput.files;
  if (!files || files.length === 0) return;
  const formData = new FormData();
  for (let i = 0; i < files.length; i++) {
    formData.append('files', files[i]);
  }
  try {
    const res = await fetch('/api/upload', {
      method: 'POST',
      body: formData,
    });
    const data = await res.json();
    if (!res.ok || !data.files) {
      addMessage('上传失败：' + (data.error || res.status), 'agent error');
      return;
    }
    for (const f of data.files) {
      attachments.push({ name: f.name, mime: f.mime, url: f.url });
    }
    fileInput.value = '';
    renderAttachments();
  } catch (e) {
    addMessage('网络错误：' + e.message, 'agent error');
  }
}

function addMessage(text, kind) {
  if (empty) { empty.remove(); empty = null; }
  const div = document.createElement('div');
  div.className = 'msg ' + kind;
  div.innerHTML = escapeHtml(text).replace(/\n/g, '<br>');
  chat.appendChild(div);
  chat.scrollTop = chat.scrollHeight;
  return div;
}

function showTyping() {
  const div = document.createElement('div');
  div.className = 'typing';
  div.textContent = 'Agent 思考中…';
  div.id = 'typing';
  chat.appendChild(div);
  chat.scrollTop = chat.scrollHeight;
  return div;
}

function removeTyping() {
  const t = document.getElementById('typing');
  if (t) t.remove();
}

async function loadSessions() {
  try {
    const res = await fetch('/api/sessions');
    const data = await res.json();
    const sessions = data.sessions || [];
    currentSessionId = data.current || null;
    renderSessions(sessions);
  } catch (e) {
    sessionsEl.textContent = '无法获取会话列表';
  }
}

function renderSessions(sessions) {
  sessionsEl.innerHTML = '';
  sessions.forEach(s => {
    const div = document.createElement('div');
    div.className = 'session' + (s.id === currentSessionId ? ' active' : '');
    div.innerHTML =
      '<span class="title">' + escapeHtml(s.title) + '</span>' +
      '<span class="meta">' + escapeHtml(s.updated_at || s.UpdatedAt || '') + '</span>' +
      '<span class="del" data-id="' + s.id + '">×</span>';
    div.querySelector('.title').addEventListener('click', () => switchSession(s.id));
    div.addEventListener('click', (e) => {
      if (e.target.classList.contains('del')) return;
      switchSession(s.id);
    });
    div.querySelector('.del').addEventListener('click', (e) => {
      e.stopPropagation();
      deleteSession(s.id);
    });
    sessionsEl.appendChild(div);
  });
}

async function switchSession(id) {
  if (busy) return;
  try {
    const res = await fetch('/api/sessions/switch', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ id: id }),
    });
    const data = await res.json();
    if (!res.ok || data.error) {
      addMessage(data.error || ('切换失败: ' + res.status), 'agent error');
      return;
    }
    currentSessionId = id;
    while (chat.firstChild) chat.removeChild(chat.firstChild);
    const emptyDiv = document.createElement('div');
    emptyDiv.className = 'empty';
    emptyDiv.textContent = '会话已切换，发送一条消息继续对话';
    chat.appendChild(emptyDiv);
    renderSessions(await loadSessionsJson());
  } catch (e) {
    addMessage('网络错误：' + e.message, 'agent error');
  }
}

async function loadSessionsJson() {
  const res = await fetch('/api/sessions');
  return (await res.json()).sessions || [];
}

async function newSession() {
  if (busy) return;
  const title = prompt('会话标题', '新会话');
  if (title === null) return;
  try {
    const res = await fetch('/api/sessions', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ title: title }),
    });
    const data = await res.json();
    if (!res.ok || data.error) {
      addMessage(data.error || ('新建失败: ' + res.status), 'agent error');
      return;
    }
    currentSessionId = data.id;
    while (chat.firstChild) chat.removeChild(chat.firstChild);
    const emptyDiv = document.createElement('div');
    emptyDiv.className = 'empty';
    emptyDiv.textContent = '新会话已创建，发送一条消息开始对话';
    chat.appendChild(emptyDiv);
    loadSessions();
  } catch (e) {
    addMessage('网络错误：' + e.message, 'agent error');
  }
}

async function deleteSession(id) {
  if (!confirm('确定删除这个会话吗？')) return;
  try {
    const res = await fetch('/api/sessions', {
      method: 'DELETE',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ id: id }),
    });
    const data = await res.json();
    if (!res.ok || data.error) {
      addMessage(data.error || ('删除失败: ' + res.status), 'agent error');
      return;
    }
    if (currentSessionId === id) {
      currentSessionId = null;
      while (chat.firstChild) chat.removeChild(chat.firstChild);
      const emptyDiv = document.createElement('div');
      emptyDiv.className = 'empty';
      emptyDiv.textContent = '当前会话已删除，请新建或切换会话';
      chat.appendChild(emptyDiv);
    }
    loadSessions();
  } catch (e) {
    addMessage('网络错误：' + e.message, 'agent error');
  }
}

async function loadTools() {
  try {
    const res = await fetch('/api/tools');
    const data = await res.json();
    const names = (data.tools || []).map(t => t.name + (t.description ? ' (' + t.description + ')' : '')).join(' · ');
    toolsList.textContent = '可用工具：' + names || '无';
  } catch (e) {
    toolsList.textContent = '无法获取工具列表';
  }
}

async function loadRAGStatus() {
  try {
    const res = await fetch('/api/rag/status');
    const data = await res.json();
    if (data.enable) {
      ragStatusEl.textContent = 'RAG: 已加载 (' + (data.chunks || 0) + ' 段)';
      ragStatusEl.style.background = '#16653a';
      ragStatusEl.style.color = '#fff';
    } else {
      ragStatusEl.textContent = 'RAG: 未加载';
      ragStatusEl.style.background = '#334155';
      ragStatusEl.style.color = '#94a3b8';
    }
  } catch (e) {
    ragStatusEl.textContent = 'RAG: 查询失败';
  }
}

async function loadPrompt() {
  try {
    const res = await fetch('/api/prompt');
    const data = await res.json();
    if (data.prompt) {
      promptInput.value = data.prompt;
    }
  } catch (e) {
    // 静默忽略
  }
}

function openRAGModal() {
  ragModal.style.display = 'block';
  ragDirInput.focus();
}

function closeRAGModal() {
  ragModal.style.display = 'none';
}

function openPromptModal() {
  loadPrompt();
  promptModal.style.display = 'block';
  promptInput.focus();
}

function closePromptModal() {
  promptModal.style.display = 'none';
}

async function saveRAGDir() {
  const dir = ragDirInput.value.trim();
  try {
    const res = await fetch('/api/rag/dir', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ dir: dir }),
    });
    const data = await res.json();
    if (!res.ok || data.error) {
      addMessage(data.error || ('设置失败: ' + res.status), 'agent error');
      return;
    }
    closeRAGModal();
    addMessage('知识库目录已更新：' + (dir || './knowledge'), 'agent');
    loadRAGStatus();
  } catch (e) {
    addMessage('网络错误：' + e.message, 'agent error');
  }
}

async function savePrompt() {
  const prompt = promptInput.value;
  try {
    const res = await fetch('/api/prompt', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ prompt: prompt }),
    });
    const data = await res.json();
    if (!res.ok || data.error) {
      addMessage(data.error || ('保存失败: ' + res.status), 'agent error');
      return;
    }
    closePromptModal();
    addMessage('系统提示词已更新', 'agent');
  } catch (e) {
    addMessage('网络错误：' + e.message, 'agent error');
  }
}

async function sendMessage() {
  if (busy) return;
  const text = input.value.trim();
  if (!text) return;
  busy = true;
  send.disabled = true;
  addMessage(text, 'user');
  input.value = '';
  input.style.height = 'auto';
  const typing = showTyping();

  let acc = '';
  try {
    const res = await fetch('/api/chat/stream', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ message: text, attachments: attachments }),
    });
    if (!res.ok) {
      removeTyping();
      addMessage('请求失败: ' + res.status, 'agent error');
      return;
    }
    const reader = res.body.getReader();
    const decoder = new TextDecoder();
    removeTyping();
    let buf = '';
    while (true) {
      const { value, done } = await reader.read();
      if (done) break;
      buf += decoder.decode(value, { stream: true });
      const lines = buf.split('\n');
      buf = lines.pop();
      for (const line of lines) {
        const trimmed = line.trim();
        if (!trimmed.startsWith('data:')) continue;
        const payload = trimmed.slice(5).trim();
        if (payload === '[DONE]') continue;
        if (payload.startsWith('{') && payload.includes('"error"')) {
          try {
            const errObj = JSON.parse(payload);
            addMessage('错误：' + errObj.error, 'agent error');
          } catch (_) {
            addMessage('流式错误', 'agent error');
          }
          continue;
        }
        acc += payload;
        const typingEl = document.getElementById('typing');
        if (typingEl) { typingEl.remove(); }
        let agentDiv = document.getElementById('streaming-agent');
        if (!agentDiv) {
          agentDiv = addMessage('', 'agent');
          agentDiv.id = 'streaming-agent';
        }
        agentDiv.textContent = acc;
        chat.scrollTop = chat.scrollHeight;
      }
    }
    if (acc === '') {
      addMessage('(空回复)', 'agent');
    }
    attachments = [];
    renderAttachments();
  } catch (e) {
    removeTyping();
    addMessage('网络错误：' + e.message, 'agent error');
  } finally {
    busy = false;
    send.disabled = false;
    input.focus();
  }
}

send.addEventListener('click', sendMessage);
input.addEventListener('keydown', function (e) {
  if (e.key === 'Enter' && !e.shiftKey) {
    e.preventDefault();
    sendMessage();
  }
});
input.addEventListener('input', function () {
  this.style.height = 'auto';
  this.style.height = Math.min(this.scrollHeight, 120) + 'px';
});

btnNew.addEventListener('click', newSession);
btnDel.addEventListener('click', () => {
  if (!currentSessionId) return;
  deleteSession(currentSessionId);
});

btnRag.addEventListener('click', openRAGModal);
btnRagCancel.addEventListener('click', closeRAGModal);
btnRagSave.addEventListener('click', saveRAGDir);
ragModal.querySelector('.modal-backdrop').addEventListener('click', closeRAGModal);

btnPrompt.addEventListener('click', openPromptModal);
btnPromptCancel.addEventListener('click', closePromptModal);
btnPromptSave.addEventListener('click', savePrompt);
promptModal.querySelector('.modal-backdrop').addEventListener('click', closePromptModal);

btnAttach.addEventListener('click', () => fileInput.click());
fileInput.addEventListener('change', uploadFiles);

input.focus();
loadSessions();
loadTools();
loadRAGStatus();
loadPrompt();
