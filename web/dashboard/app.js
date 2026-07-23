// Chiral-Recall Dashboard — session list, turn timeline, and diff viewer.

async function loadSessions() {
    const resp = await fetch('/api/sessions');
    const data = await resp.json();
    const container = document.getElementById('sessions');
    container.innerHTML = '';
    for (const session of data.sessions || []) {
        const card = document.createElement('div');
        card.className = 'session-card';
        card.innerHTML = `
            <div class="session-id">${escapeHtml(session.id)}</div>
            <div class="session-meta">${escapeHtml(session.provider)} | ${escapeHtml(session.model)}</div>
            <div class="session-stats">${session.turn_count} turns | ${hitRate(session)}% hit rate</div>
        `;
        card.onclick = () => selectSession(session.id);
        container.appendChild(card);
    }
}

function hitRate(s) {
    const total = s.cache_hits + s.cache_misses;
    return total === 0 ? 0 : Math.round(s.cache_hits / total * 100);
}

async function selectSession(id) {
    const resp = await fetch('/api/sessions/' + encodeURIComponent(id));
    const data = await resp.json();

    const timeline = document.getElementById('turn-timeline');
    const turns = data.turns || [];
    timeline.innerHTML = '<h2>Turns</h2>';

    // Show most recent turns first.
    const sorted = turns.slice().sort((a, b) => b.turn_number - a.turn_number);
    for (const t of sorted) {
        const div = document.createElement('div');
        const hit = t.cache_hit === true;
        div.className = 'turn ' + (hit ? 'hit' : 'miss');
        div.textContent = 'Turn #' + t.turn_number + ': ' + (hit ? 'HIT' : 'MISS');
        if (t.diff_type) div.textContent += ' | ' + t.diff_type;
        div.onclick = () => showTurn(id, t.turn_number);
        timeline.appendChild(div);
    }
}

async function showTurn(sessionId, turnNum) {
    const resp = await fetch('/api/turns/' + encodeURIComponent(sessionId + '_' + turnNum) + '/diff');
    const data = await resp.json();

    const viewer = document.getElementById('diff-viewer');
    if (!data.diff) {
        viewer.innerHTML = '<p>First turn \u2014 no previous to diff against.</p>';
        return;
    }
    viewer.innerHTML = `
        <h3>Diff: ${escapeHtml(data.diff_type || 'unknown')}</h3>
        <pre class="diff-output">${escapeHtml(data.raw || '')}</pre>
    `;
}

function escapeHtml(s) {
    return (s || '').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
}

loadSessions();
