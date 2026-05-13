/**
 * PT RSS Monitor - 前端应用逻辑
 */

// ==================== API 层 ====================
const API = {
    async get(url) {
        const resp = await fetch(url);
        return resp.json();
    },
    async post(url, data = {}) {
        const resp = await fetch(url, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(data),
        });
        return resp.json();
    },
    async put(url, data = {}) {
        const resp = await fetch(url, {
            method: 'PUT',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(data),
        });
        return resp.json();
    },
    async del(url) {
        const resp = await fetch(url, { method: 'DELETE' });
        return resp.json();
    },
};

// ==================== 全局状态 ====================
let currentPage = 'dashboard';
let torrentPage = 1;
let debounceTimer = null;

// ==================== 路由 ====================
document.querySelectorAll('.nav-item').forEach(item => {
    item.addEventListener('click', () => {
        const page = item.dataset.page;
        navigateTo(page);
    });
});

function navigateTo(page) {
    currentPage = page;
    document.querySelectorAll('.nav-item').forEach(n => n.classList.remove('active'));
    document.querySelector(`.nav-item[data-page="${page}"]`)?.classList.add('active');
    document.querySelectorAll('.page-section').forEach(s => s.classList.remove('active'));
    document.getElementById(`page-${page}`)?.classList.add('active');
    loadPageData(page);
}

function loadPageData(page) {
    switch (page) {
        case 'dashboard': loadDashboard(); break;
        case 'subscriptions': loadSubscriptions(); break;
        case 'torrents': loadTorrents(); break;
        case 'rss': loadSources(); break;
        case 'rules': loadRules(); break;
        case 'settings': loadSettings(); break;
    }
}

// ==================== Toast ====================
function showToast(message, type = 'info') {
    const container = document.getElementById('toast-container');
    const toast = document.createElement('div');
    toast.className = `toast toast-${type}`;
    toast.textContent = message;
    container.appendChild(toast);
    setTimeout(() => {
        toast.style.opacity = '0';
        toast.style.transform = 'translateX(100%)';
        toast.style.transition = 'all 0.3s ease';
        setTimeout(() => toast.remove(), 300);
    }, 3000);
}

// ==================== Modal ====================
function showModal(title, bodyHtml, footerHtml, wide = false) {
    document.getElementById('modal-title').textContent = title;
    document.getElementById('modal-body').innerHTML = bodyHtml;
    document.getElementById('modal-footer').innerHTML = footerHtml;
    const modal = document.getElementById('modal');
    if (wide) modal.classList.add('modal-wide');
    else modal.classList.remove('modal-wide');
    document.getElementById('modal-overlay').classList.add('active');
}

function closeModal() {
    document.getElementById('modal-overlay').classList.remove('active');
    document.getElementById('modal').classList.remove('modal-wide');
}

document.getElementById('modal-overlay').addEventListener('click', (e) => {
    if (e.target === e.currentTarget) closeModal();
});

// ==================== 仪表盘 ====================
async function loadDashboard() {
    try {
        const data = await API.get('/api/dashboard');

        const statsHtml = `
            <div class="stat-card"><div class="stat-label">RSS 源</div><div class="stat-value">${data.rss_count}</div></div>
            <div class="stat-card"><div class="stat-label">种子总数</div><div class="stat-value">${data.torrent_count}</div></div>
            <div class="stat-card"><div class="stat-label">已识别</div><div class="stat-value">${data.identified_count}</div></div>
            <div class="stat-card"><div class="stat-label">未识别</div><div class="stat-value">${data.unidentified_count}</div></div>
            <div class="stat-card"><div class="stat-label">已下载</div><div class="stat-value">${data.downloaded_count}</div></div>
            <div class="stat-card"><div class="stat-label">自动规则</div><div class="stat-value">${data.rule_count}</div></div>
            <div class="stat-card"><div class="stat-label">订阅数</div><div class="stat-value">${data.subscription_count}</div></div>
        `;
        document.getElementById('stats-grid').innerHTML = statsHtml;

        // 订阅概览
        const subList = document.getElementById('sub-preview-list');
        if (data.subscriptions && data.subscriptions.length > 0) {
            subList.innerHTML = data.subscriptions.map(s => `
                <div class="sub-preview-item">
                    ${s.poster_url
                        ? `<img class="sub-preview-poster" src="${s.poster_url}" alt="" loading="lazy">`
                        : `<div class="sub-preview-poster" style="display:flex;align-items:center;justify-content:center;font-size:1rem">📺</div>`
                    }
                    <div class="sub-preview-info">
                        <div class="sub-preview-name">${s.title}</div>
                        <div class="sub-preview-meta">${s.tmdb_type === 'tv' ? '剧集' : '电影'} · ${s.year || ''}</div>
                    </div>
                    <span class="sub-preview-count">${s.downloaded_count} 已下载</span>
                </div>
            `).join('');
        } else {
            subList.innerHTML = '<div class="empty-state" style="padding:20px"><p>暂无订阅</p></div>';
        }

        // 最近下载
        const dlList = document.getElementById('download-list');
        if (data.recent_downloads && data.recent_downloads.length > 0) {
            dlList.innerHTML = data.recent_downloads.map(d => `
                <li class="download-item">
                    ${d.poster_url
                        ? `<img class="download-poster" src="${d.poster_url}" alt="" loading="lazy">`
                        : `<div class="download-poster" style="display:flex;align-items:center;justify-content:center;font-size:0.9rem">📥</div>`
                    }
                    <div class="download-info">
                        <div class="download-name">${d.parsed_name || d.title}</div>
                        <div class="download-time">${d.site_name || ''} · ${formatTime(d.updated_at)}</div>
                    </div>
                </li>
            `).join('');
        } else {
            dlList.innerHTML = '<div class="empty-state" style="padding:20px"><p>暂无下载</p></div>';
        }

        // 最近活动
        const actList = document.getElementById('activity-list');
        if (data.recent && data.recent.length > 0) {
            actList.innerHTML = data.recent.map(item => `
                <li class="activity-item">
                    ${item.poster_url
                        ? `<img class="activity-poster" src="${item.poster_url}" alt="" loading="lazy">`
                        : `<div class="activity-poster" style="display:flex;align-items:center;justify-content:center;font-size:1.2rem">🎬</div>`
                    }
                    <div class="activity-info">
                        <div class="activity-name">${item.parsed_name || item.title}</div>
                        <div class="activity-time">
                            <span class="status-badge status-${item.status}">${statusLabel(item.status)}</span>
                            · ${formatTime(item.created_at)}
                        </div>
                    </div>
                </li>
            `).join('');
        } else {
            actList.innerHTML = '<div class="empty-state" style="padding:20px"><p>暂无活动</p></div>';
        }
    } catch (e) {
        console.error('加载仪表盘失败:', e);
    }
}

// ==================== 订阅管理 ====================
async function loadSubscriptions() {
    try {
        const subs = await API.get('/api/subscriptions');
        const grid = document.getElementById('subscription-grid');

        if (subs.length === 0) {
            grid.innerHTML = '<div class="empty-state" style="grid-column:1/-1"><h3>暂无订阅</h3><p>点击「添加订阅」搜索 TMDB 并订阅影视</p></div>';
            return;
        }

        grid.innerHTML = subs.map(s => {
            const filters = [];
            if (s.resolution_filter) filters.push(...s.resolution_filter.split(',').map(f => f.trim()));
            if (s.codec_filter) filters.push(...s.codec_filter.split(',').map(f => f.trim()));
            if (s.source_filter) filters.push(...s.source_filter.split(',').map(f => f.trim()));
            if (s.group_filter) filters.push(...s.group_filter.split(',').map(f => f.trim()));
            if (s.season_filter) filters.push(...s.season_filter.split(',').map(f => f.trim()));

            return `
                <div class="sub-card ${s.enabled ? '' : 'disabled'}">
                    <div class="sub-card-poster">
                        ${s.poster_url
                            ? `<img src="${s.poster_url}" alt="${escapeHtml(s.title)}" loading="lazy">`
                            : `<div style="display:flex;align-items:center;justify-content:center;height:100%;font-size:2rem">📺</div>`
                        }
                        ${s.rating ? `<span class="sub-rating">⭐ ${s.rating.toFixed(1)}</span>` : ''}
                    </div>
                    <div class="sub-card-body">
                        <div class="sub-card-title">${escapeHtml(s.title)}</div>
                        <div class="sub-card-original">${escapeHtml(s.original_title || '')} · ${s.year || ''} · ${s.tmdb_type === 'tv' ? '剧集' : '电影'}</div>
                        ${filters.length > 0
                            ? `<div class="sub-card-filters">${filters.map(f => `<span class="sub-filter-tag">${escapeHtml(f)}</span>`).join('')}</div>`
                            : ''
                        }
                        <div class="sub-card-stats">
                            <span>📥 已下载 ${s.downloaded_count} 个</span>
                            ${s.save_path ? `<span>📁 ${escapeHtml(s.save_path)}</span>` : ''}
                        </div>
                        <div class="sub-card-actions">
                        <button class="btn btn-ghost btn-sm" onclick="showSubscriptionDetail(${s.id})">📋 详情</button>
                            <button class="btn btn-ghost btn-sm" onclick="editSubscription(${s.id})">✏️ 筛选</button>
                            <label class="toggle" style="margin-left:auto">
                                <input type="checkbox" ${s.enabled ? 'checked' : ''} onchange="toggleSubscription(${s.id}, this.checked)">
                                <span class="toggle-slider"></span>
                            </label>
                            <button class="btn btn-ghost btn-sm" onclick="deleteSubscription(${s.id})" style="color:var(--danger)">🗑</button>
                        </div>
                    </div>
                </div>
            `;
        }).join('');
    } catch (e) {
        console.error('加载订阅失败:', e);
    }
}

async function showSubscriptionDetail(id) {
    try {
        const s = await API.get(`/api/subscriptions/${id}`);
        const posterHtml = s.poster_url
            ? `<img src="${s.poster_url}" style="width:160px;border-radius:12px;flex-shrink:0" alt="">`
            : '<div style="width:160px;height:240px;background:var(--glass-bg);border-radius:12px;display:flex;align-items:center;justify-content:center;font-size:3rem;flex-shrink:0">📺</div>';

        const filters = [];
        if (s.resolution_filter) filters.push(...s.resolution_filter.split(',').map(f => f.trim()));
        if (s.codec_filter) filters.push(...s.codec_filter.split(',').map(f => f.trim()));
        if (s.source_filter) filters.push(...s.source_filter.split(',').map(f => f.trim()));
        if (s.group_filter) filters.push(...s.group_filter.split(',').map(f => f.trim()));
        if (s.season_filter) filters.push(...s.season_filter.split(',').map(f => f.trim()));

        showModal('订阅详情', `
            <div style="display:flex;gap:20px;flex-wrap:wrap">
                ${posterHtml}
                <div style="flex:1;min-width:240px">
                    <h3 style="margin:0 0 8px">${escapeHtml(s.title)}</h3>
                    ${s.original_title ? `<div style="font-size:0.82rem;color:var(--text-tertiary);margin-bottom:8px">${escapeHtml(s.original_title)}</div>` : ''}
                    <div style="display:flex;gap:6px;flex-wrap:wrap;margin-bottom:12px">
                        ${s.rating ? `<span class="torrent-tag">⭐ ${s.rating.toFixed(1)}</span>` : ''}
                        ${s.year ? `<span class="torrent-tag">${s.year}</span>` : ''}
                        <span class="torrent-tag">${s.tmdb_type === 'tv' ? '剧集' : '电影'}</span>
                        <span class="torrent-tag">${s.enabled ? '✅ 启用' : '❌ 禁用'}</span>
                    </div>
                    <div style="font-size:0.85rem;line-height:1.6;color:var(--text-secondary);margin-bottom:12px;max-height:120px;overflow-y:auto">
                        ${escapeHtml(s.overview || '暂无简介')}
                    </div>
                    <div style="font-size:0.78rem;color:var(--text-tertiary);display:grid;grid-template-columns:auto 1fr;gap:4px 12px">
                        ${s.tmdb_id ? `<span>TMDB：</span><span>${s.tmdb_type}/${s.tmdb_id}</span>` : ''}
                        <span>已下载：</span><span>${s.downloaded_count} 个</span>
                        ${s.save_path ? `<span>保存路径：</span><span>${escapeHtml(s.save_path)}</span>` : ''}
                        ${s.qb_category ? `<span>分类：</span><span>${escapeHtml(s.qb_category)}</span>` : ''}
                    </div>
                    ${filters.length > 0 ? `
                        <div style="margin-top:12px;padding-top:8px;border-top:1px solid var(--border)">
                            <div style="font-size:0.78rem;color:var(--text-tertiary);margin-bottom:4px">筛选条件：</div>
                            <div class="sub-card-filters">${filters.map(f => `<span class="sub-filter-tag">${escapeHtml(f)}</span>`).join('')}</div>
                        </div>
                    ` : ''}
                </div>
            </div>
        `, `
            <button class="btn btn-ghost" onclick="editSubscription(${s.id});closeModal()">✏️ 编辑筛选</button>
            <button class="btn btn-ghost" onclick="closeModal()">关闭</button>
        `);
    } catch (e) {
        showToast('获取订阅详情失败', 'error');
    }
}

function showSearchSubscribeModal() {
    showModal('添加订阅 - 搜索 TMDB', `
        <div class="tmdb-search-bar">
            <input class="form-input" id="tmdb-search-input" type="text" placeholder="输入影视名称或 TMDB ID 搜索…" onkeydown="if(event.key==='Enter')searchTmdb()">
            <button class="btn btn-primary" onclick="searchTmdb()">搜索</button>
        </div>
        <div class="tmdb-results" id="tmdb-results">
            <div class="empty-state" style="padding:30px"><p>输入影视名称搜索 TMDB</p></div>
        </div>
    `, '', true);

    setTimeout(() => document.getElementById('tmdb-search-input')?.focus(), 300);
}

async function searchTmdb() {
    const q = document.getElementById('tmdb-search-input')?.value?.trim();
    if (!q) return;

    const container = document.getElementById('tmdb-results');
    container.innerHTML = '<div class="loading-overlay"><div class="spinner"></div></div>';

    try {
        const results = await API.get(`/api/tmdb/search?q=${encodeURIComponent(q)}`);
        if (results.length === 0) {
            container.innerHTML = '<div class="empty-state" style="padding:20px"><p>未找到匹配结果</p></div>';
            return;
        }

        container.innerHTML = results.map((r, i) => `
            <div class="tmdb-result-item" onclick='selectTmdbResult(${JSON.stringify(r).replace(/'/g, "&#39;")})'>
                ${r.poster_url
                    ? `<img class="tmdb-result-poster" src="${r.poster_url}" alt="" loading="lazy">`
                    : `<div class="tmdb-result-poster" style="display:flex;align-items:center;justify-content:center;font-size:1.2rem">🎬</div>`
                }
                <div class="tmdb-result-info">
                    <div class="tmdb-result-title">${escapeHtml(r.title)}</div>
                    <div class="tmdb-result-original">${escapeHtml(r.original_title || '')}</div>
                    <div class="tmdb-result-meta">
                        <span class="tmdb-result-type">${r.tmdb_type === 'tv' ? '剧集' : '电影'}</span>
                        <span>${r.year || ''}</span>
                        ${r.rating ? `<span style="color:#ffd700">⭐ ${r.rating.toFixed(1)}</span>` : ''}
                    </div>
                </div>
            </div>
        `).join('');
    } catch (e) {
        container.innerHTML = '<div class="empty-state" style="padding:20px"><p>搜索失败</p></div>';
    }
}

function selectTmdbResult(result) {
    // 切换到订阅筛选表单
    showModal(`订阅 - ${result.title}`, `
        <div style="display:flex;gap:14px;margin-bottom:16px;padding-bottom:14px;border-bottom:1px solid var(--border-subtle)">
            ${result.poster_url
                ? `<img src="${result.poster_url}" style="width:60px;height:86px;border-radius:8px;object-fit:cover">`
                : ''
            }
            <div>
                <div style="font-weight:600">${escapeHtml(result.title)}</div>
                <div style="font-size:0.78rem;color:var(--text-tertiary)">${escapeHtml(result.original_title || '')} · ${result.year || ''}</div>
                <div style="font-size:0.78rem;margin-top:4px">
                    <span class="tmdb-result-type">${result.tmdb_type === 'tv' ? '剧集' : '电影'}</span>
                    ${result.rating ? `<span style="color:#ffd700;margin-left:6px">⭐ ${result.rating.toFixed(1)}</span>` : ''}
                </div>
            </div>
        </div>
        <p style="font-size:0.82rem;color:var(--text-secondary);margin-bottom:12px">自定义筛选条件（留空表示不限制）：</p>
        <div class="sub-filter-form">
            <div class="form-group">
                <label class="form-label">分辨率</label>
                <input class="form-input" id="sub-res" placeholder="2160p,1080p">
            </div>
            <div class="form-group">
                <label class="form-label">编码</label>
                <input class="form-input" id="sub-codec" placeholder="HEVC,x265">
            </div>
            <div class="form-group">
                <label class="form-label">来源</label>
                <input class="form-input" id="sub-source" placeholder="BluRay,REMUX,WEB-DL">
            </div>
            <div class="form-group">
                <label class="form-label">制作组</label>
                <input class="form-input" id="sub-group" placeholder="">
            </div>
            <div class="form-group">
                <label class="form-label">站点</label>
                <input class="form-input" id="sub-site" placeholder="">
            </div>
            <div class="form-group">
                <label class="form-label">季筛选 (剧集)</label>
                <input class="form-input" id="sub-season" placeholder="S01,S02" ${result.tmdb_type !== 'tv' ? 'disabled' : ''}>
            </div>
            <div class="form-group">
                <label class="form-label">qB 保存路径</label>
                <input class="form-input" id="sub-save-path" placeholder="/downloads">
            </div>
            <div class="form-group">
                <label class="form-label">qB 分类</label>
                <input class="form-input" id="sub-qb-cat" placeholder="PT">
            </div>
        </div>
        <div style="margin-top:12px;display:flex;align-items:center;gap:8px">
            <label class="toggle">
                <input type="checkbox" id="sub-search-existing">
                <span class="toggle-slider"></span>
            </label>
            <span style="font-size:0.82rem;color:var(--text-secondary)">搜索并下载现有种子库中的匹配种子</span>
        </div>
    `, `
        <button class="btn btn-ghost" onclick="showSearchSubscribeModal()">← 返回搜索</button>
        <button class="btn btn-primary" onclick="doSubscribe()">📺 确认订阅</button>
    `, true);

    // 存储临时选中的结果
    window._selectedTmdb = result;

    // 加载默认模板并预填
    API.get('/api/settings').then(s => {
        const setVal = (id, key) => {
            const el = document.getElementById(id);
            if (el && !el.value && s[key]) el.value = s[key];
        };
        setVal('sub-res', 'sub_default_resolution');
        setVal('sub-codec', 'sub_default_codec');
        setVal('sub-source', 'sub_default_source');
        setVal('sub-group', 'sub_default_group');
        setVal('sub-site', 'sub_default_site');
        setVal('sub-save-path', 'sub_default_save_path');
        setVal('sub-qb-cat', 'sub_default_qb_category');
    }).catch(() => {});
}

async function doSubscribe() {
    const r = window._selectedTmdb;
    if (!r) return;

    try {
        const res = await API.post('/api/subscriptions', {
            tmdb_id: r.tmdb_id,
            tmdb_type: r.tmdb_type,
            title: r.title,
            original_title: r.original_title || '',
            poster_url: r.poster_url || '',
            backdrop_url: r.backdrop_url || '',
            rating: r.rating || 0,
            overview: r.overview || '',
            year: r.year || '',
            resolution_filter: document.getElementById('sub-res')?.value || '',
            codec_filter: document.getElementById('sub-codec')?.value || '',
            source_filter: document.getElementById('sub-source')?.value || '',
            group_filter: document.getElementById('sub-group')?.value || '',
            site_filter: document.getElementById('sub-site')?.value || '',
            season_filter: document.getElementById('sub-season')?.value || '',
            save_path: document.getElementById('sub-save-path')?.value || '',
            qb_category: document.getElementById('sub-qb-cat')?.value || '',
            search_existing: document.getElementById('sub-search-existing')?.checked || false,
        });

        if (res.error) {
            showToast(res.error, 'error');
        } else {
            showToast(res.message || '订阅成功', 'success');
            closeModal();
            if (currentPage === 'subscriptions') loadSubscriptions();
        }
    } catch (e) {
        showToast('订阅失败', 'error');
    }
}

function editSubscription(id) {
    // 先获取订阅数据再显示编辑表单
    API.get('/api/subscriptions').then(subs => {
        const s = subs.find(x => x.id === id);
        if (!s) return;

        showModal(`编辑筛选 - ${s.title}`, `
            <div class="sub-filter-form">
                <div class="form-group">
                    <label class="form-label">分辨率</label>
                    <input class="form-input" id="edit-sub-res" value="${escapeHtml(s.resolution_filter || '')}">
                </div>
                <div class="form-group">
                    <label class="form-label">编码</label>
                    <input class="form-input" id="edit-sub-codec" value="${escapeHtml(s.codec_filter || '')}">
                </div>
                <div class="form-group">
                    <label class="form-label">来源</label>
                    <input class="form-input" id="edit-sub-source" value="${escapeHtml(s.source_filter || '')}">
                </div>
                <div class="form-group">
                    <label class="form-label">制作组</label>
                    <input class="form-input" id="edit-sub-group" value="${escapeHtml(s.group_filter || '')}">
                </div>
                <div class="form-group">
                    <label class="form-label">站点</label>
                    <input class="form-input" id="edit-sub-site" value="${escapeHtml(s.site_filter || '')}">
                </div>
                <div class="form-group">
                    <label class="form-label">季筛选</label>
                    <input class="form-input" id="edit-sub-season" value="${escapeHtml(s.season_filter || '')}">
                </div>
                <div class="form-group">
                    <label class="form-label">qB 保存路径</label>
                    <input class="form-input" id="edit-sub-path" value="${escapeHtml(s.save_path || '')}">
                </div>
                <div class="form-group">
                    <label class="form-label">qB 分类</label>
                    <input class="form-input" id="edit-sub-cat" value="${escapeHtml(s.qb_category || '')}">
                </div>
            </div>
        `, `
            <button class="btn btn-ghost" onclick="closeModal()">取消</button>
            <button class="btn btn-primary" onclick="doEditSubscription(${id})">💾 保存</button>
        `);
    });
}

async function doEditSubscription(id) {
    try {
        await API.put(`/api/subscriptions/${id}`, {
            resolution_filter: document.getElementById('edit-sub-res').value,
            codec_filter: document.getElementById('edit-sub-codec').value,
            source_filter: document.getElementById('edit-sub-source').value,
            group_filter: document.getElementById('edit-sub-group').value,
            site_filter: document.getElementById('edit-sub-site').value,
            season_filter: document.getElementById('edit-sub-season').value,
            save_path: document.getElementById('edit-sub-path').value,
            qb_category: document.getElementById('edit-sub-cat').value,
        });
        showToast('筛选条件已更新', 'success');
        closeModal();
        loadSubscriptions();
    } catch (e) {
        showToast('更新失败', 'error');
    }
}

async function toggleSubscription(id, enabled) {
    await API.put(`/api/subscriptions/${id}`, { enabled: enabled ? 1 : 0 });
}

async function deleteSubscription(id) {
    if (!confirm('确认取消订阅？')) return;
    try {
        await API.del(`/api/subscriptions/${id}`);
        showToast('已取消订阅', 'info');
        loadSubscriptions();
    } catch (e) {
        showToast('取消失败', 'error');
    }
}

async function checkSubscriptions() {
    try {
        showToast('正在检查订阅匹配…', 'info');
        const res = await API.post('/api/subscriptions/check');
        showToast(res.message, 'success');
    } catch (e) {
        showToast('检查失败', 'error');
    }
}

// ==================== 种子列表(多选) ====================
const selectedTorrents = new Set();
let currentTorrentIds = [];

function updateBatchBar() {
    const bar = document.getElementById('batch-bar');
    const count = document.getElementById('batch-count');
    if (bar) bar.style.display = selectedTorrents.size > 0 ? 'block' : 'none';
    if (count) count.textContent = `已选 ${selectedTorrents.size} 个`;
}

function toggleTorrentSelect(id) {
    if (selectedTorrents.has(id)) selectedTorrents.delete(id);
    else selectedTorrents.add(id);
    const card = document.querySelector(`[data-torrent-id="${id}"]`);
    if (card) card.classList.toggle('selected', selectedTorrents.has(id));
    const cb = document.getElementById(`cb-${id}`);
    if (cb) cb.checked = selectedTorrents.has(id);
    updateBatchBar();
}

function selectAllTorrents() {
    currentTorrentIds.forEach(id => {
        selectedTorrents.add(id);
        const card = document.querySelector(`[data-torrent-id="${id}"]`);
        if (card) card.classList.add('selected');
        const cb = document.getElementById(`cb-${id}`);
        if (cb) cb.checked = true;
    });
    updateBatchBar();
}

function clearSelection() {
    selectedTorrents.forEach(id => {
        const card = document.querySelector(`[data-torrent-id="${id}"]`);
        if (card) card.classList.remove('selected');
        const cb = document.getElementById(`cb-${id}`);
        if (cb) cb.checked = false;
    });
    selectedTorrents.clear();
    updateBatchBar();
}

async function batchDownload() {
    if (selectedTorrents.size === 0) return;
    if (!confirm(`确认下载选中的 ${selectedTorrents.size} 个种子？`)) return;
    try {
        showToast('正在批量下载…', 'info');
        const res = await API.post('/api/torrents/batch-download', { ids: [...selectedTorrents] });
        showToast(res.message, 'success');
        clearSelection();
        loadTorrents();
    } catch (e) { showToast('批量下载失败', 'error'); }
}

async function batchDelete() {
    if (selectedTorrents.size === 0) return;
    if (!confirm(`确认删除选中的 ${selectedTorrents.size} 个种子记录？`)) return;
    try {
        const res = await API.post('/api/torrents/batch-delete', { ids: [...selectedTorrents] });
        showToast(res.message, 'info');
        clearSelection();
        loadTorrents();
    } catch (e) { showToast('批量删除失败', 'error'); }
}

async function loadTorrents() {
    const search = document.getElementById('filter-search')?.value || '';
    const status = document.getElementById('filter-status')?.value || '';
    const mediaType = document.getElementById('filter-type')?.value || '';

    try {
        const data = await API.get(
            `/api/torrents?page=${torrentPage}&per_page=24&search=${encodeURIComponent(search)}&status=${status}&media_type=${mediaType}`
        );

        const grid = document.getElementById('torrent-grid');
        currentTorrentIds = data.items.map(t => t.id);

        if (data.items.length === 0) {
            grid.innerHTML = '<div class="empty-state" style="grid-column:1/-1"><h3>暂无种子</h3><p>添加 RSS 源并刷新以获取种子</p></div>';
        } else {
            grid.innerHTML = data.items.map(t => `
                <div class="torrent-card ${selectedTorrents.has(t.id) ? 'selected' : ''}" data-torrent-id="${t.id}">
                    <div class="torrent-poster">
                        <label class="torrent-checkbox" onclick="event.stopPropagation()">
                            <input type="checkbox" id="cb-${t.id}" ${selectedTorrents.has(t.id) ? 'checked' : ''} onchange="toggleTorrentSelect(${t.id})">
                        </label>
                        ${t.poster_url
                            ? `<img src="${t.poster_url}" alt="${t.parsed_name}" loading="lazy">`
                            : `<span class="no-poster">🎬</span>`
                        }
                        ${t.rating ? `<span class="torrent-rating">⭐ ${t.rating.toFixed(1)}</span>` : ''}
                        <span class="torrent-badge">${t.media_type === 'tv' ? '剧集' : '电影'}</span>
                    </div>
                    <div class="torrent-info">
                        <div class="torrent-title" title="${escapeHtml(t.title)}">${t.parsed_name || t.title}</div>
                        <div class="torrent-meta">
                            ${t.year ? `<span class="torrent-tag">${t.year}</span>` : ''}
                            ${t.season ? `<span class="torrent-tag">${t.season}${t.episode || ''}</span>` : ''}
                            <span class="torrent-tag">${t.size_formatted}</span>
                            ${t.site_name ? `<span class="torrent-tag">${t.site_name}</span>` : ''}
                            <span class="status-badge status-${t.status}">${statusLabel(t.status)}</span>
                        </div>
                        <div class="torrent-overview">${t.overview || t.title}</div>
                        <div class="torrent-actions">
                            ${t.status !== 'downloaded'
                                ? `<button class="btn btn-success btn-sm" onclick="downloadTorrent(${t.id})">📥 下载</button>`
                                : `<button class="btn btn-ghost btn-sm" disabled>✅ 已下载</button>`
                            }
                            <button class="btn btn-ghost btn-sm" onclick="reIdentify(${t.id}, '${escapeAttr(t.parsed_name)}', ${t.year || 'null'}, '${t.media_type}')">🔍 识别</button>
                            <button class="btn btn-ghost btn-sm" onclick="showTorrentDetail(${t.id})">📋 详情</button>
                            ${t.tmdb_id ? `<button class="btn btn-ghost btn-sm" onclick="subscribeTorrent(${t.id})">📺 订阅</button>` : ''}
                            <button class="btn btn-ghost btn-sm" onclick="deleteTorrent(${t.id})" style="margin-left:auto;color:var(--danger)">🗑</button>
                        </div>
                    </div>
                </div>
            `).join('');
        }

        renderPagination(data.page, data.pages);
        updateBatchBar();
    } catch (e) {
        console.error('加载种子列表失败:', e);
    }
}

function debounceLoadTorrents() {
    clearTimeout(debounceTimer);
    debounceTimer = setTimeout(() => {
        torrentPage = 1;
        loadTorrents();
    }, 400);
}

function renderPagination(current, totalPages) {
    const pag = document.getElementById('pagination');
    if (totalPages <= 1) { pag.innerHTML = ''; return; }

    let html = `<button ${current <= 1 ? 'disabled' : ''} onclick="goPage(${current - 1})">‹</button>`;

    const start = Math.max(1, current - 2);
    const end = Math.min(totalPages, current + 2);

    if (start > 1) html += `<button onclick="goPage(1)">1</button>`;
    if (start > 2) html += `<button disabled>…</button>`;

    for (let i = start; i <= end; i++) {
        html += `<button class="${i === current ? 'active' : ''}" onclick="goPage(${i})">${i}</button>`;
    }

    if (end < totalPages - 1) html += `<button disabled>…</button>`;
    if (end < totalPages) html += `<button onclick="goPage(${totalPages})">${totalPages}</button>`;

    html += `<button ${current >= totalPages ? 'disabled' : ''} onclick="goPage(${current + 1})">›</button>`;

    pag.innerHTML = html;
}

function goPage(page) {
    torrentPage = page;
    loadTorrents();
    window.scrollTo({ top: 0, behavior: 'smooth' });
}

async function downloadTorrent(id) {
    try {
        const res = await API.post(`/api/torrents/${id}/download`);
        showToast(res.message, res.success ? 'success' : 'error');
        if (res.success) loadTorrents();
    } catch (e) {
        showToast('下载请求失败', 'error');
    }
}

async function deleteTorrent(id) {
    if (!confirm('确认删除此种子记录？')) return;
    try {
        await API.del(`/api/torrents/${id}`);
        showToast('已删除', 'info');
        selectedTorrents.delete(id);
        loadTorrents();
    } catch (e) {
        showToast('删除失败', 'error');
    }
}

function reIdentify(id, name, year, type) {
    showModal('重新识别', `
        <div class="form-group">
            <label class="form-label">片名</label>
            <input class="form-input" id="re-id-name" value="${escapeHtml(name)}">
        </div>
        <div class="form-row">
            <div class="form-group">
                <label class="form-label">年份</label>
                <input class="form-input" id="re-id-year" type="number" value="${year || ''}">
            </div>
            <div class="form-group">
                <label class="form-label">类型</label>
                <select class="form-select" id="re-id-type">
                    <option value="movie" ${type === 'movie' ? 'selected' : ''}>电影</option>
                    <option value="tv" ${type === 'tv' ? 'selected' : ''}>剧集</option>
                </select>
            </div>
        </div>
    `, `
        <button class="btn btn-ghost" onclick="closeModal()">取消</button>
        <button class="btn btn-primary" onclick="doReIdentify(${id})">🔍 搜索</button>
    `);
}

async function doReIdentify(id) {
    const name = document.getElementById('re-id-name').value;
    const year = document.getElementById('re-id-year').value;
    const type = document.getElementById('re-id-type').value;

    try {
        const res = await API.post(`/api/torrents/${id}/identify`, {
            name, year: year ? parseInt(year) : null, media_type: type
        });

        if (res.success) {
            showToast('识别成功: ' + (res.result.title || ''), 'success');
            closeModal();
            loadTorrents();
        } else {
            showToast(res.message || '未找到匹配结果', 'error');
        }
    } catch (e) {
        showToast('识别请求失败', 'error');
    }
}

async function identifyAll() {
    try {
        showToast('正在识别…', 'info');
        const res = await API.post('/api/torrents/identify-all');
        showToast(res.message, 'success');
        loadTorrents();
    } catch (e) {
        showToast('识别失败', 'error');
    }
}


// ==================== 种子详情弹窗 ====================
async function showTorrentDetail(id) {
    try {
        const t = await API.get(`/api/torrents/${id}`);
        const posterHtml = t.poster_url
            ? `<img src="${t.poster_url}" style="width:160px;border-radius:12px;flex-shrink:0" alt="">`
            : '<div style="width:160px;height:240px;background:var(--glass-bg);border-radius:12px;display:flex;align-items:center;justify-content:center;font-size:3rem;flex-shrink:0">🎬</div>';

        showModal('种子详情', `
            <div style="display:flex;gap:20px;flex-wrap:wrap">
                ${posterHtml}
                <div style="flex:1;min-width:240px">
                    <h3 style="margin:0 0 8px">${escapeHtml(t.parsed_name || t.title)}</h3>
                    ${t.original_title ? `<div style="font-size:0.82rem;color:var(--text-tertiary);margin-bottom:8px">${escapeHtml(t.original_title)}</div>` : ''}
                    <div style="display:flex;gap:6px;flex-wrap:wrap;margin-bottom:12px">
                        ${t.rating ? `<span class="torrent-tag">⭐ ${t.rating.toFixed(1)}</span>` : ''}
                        ${t.year ? `<span class="torrent-tag">${t.year}</span>` : ''}
                        <span class="torrent-tag">${t.media_type === 'tv' ? '剧集' : '电影'}</span>
                        ${t.season ? `<span class="torrent-tag">${t.season}${t.episode || ''}</span>` : ''}
                        <span class="status-badge status-${t.status}">${statusLabel(t.status)}</span>
                    </div>
                    <div style="font-size:0.85rem;line-height:1.6;color:var(--text-secondary);margin-bottom:12px;max-height:120px;overflow-y:auto">
                        ${escapeHtml(t.overview || '暂无简介')}
                    </div>
                    <div style="font-size:0.78rem;color:var(--text-tertiary);display:grid;grid-template-columns:auto 1fr;gap:4px 12px">
                        <span>大小：</span><span>${t.size_formatted}</span>
                        <span>站点：</span><span>${escapeHtml(t.site_name || '-')}</span>
                        <span>分类：</span><span>${escapeHtml(t.category || '-')}</span>
                        ${t.tmdb_id ? `<span>TMDB：</span><span>${t.tmdb_type}/${t.tmdb_id}</span>` : ''}
                        <span>来源：</span><span>${formatTime(t.pub_date) || formatTime(t.created_at)}</span>
                    </div>
                </div>
            </div>
            <div style="margin-top:16px;padding-top:12px;border-top:1px solid var(--border)">
                <div style="font-size:0.78rem;color:var(--text-tertiary);word-break:break-all">
                    <strong>原始标题：</strong>${escapeHtml(t.title)}
                </div>
                ${t.detail_url ? `<div style="font-size:0.78rem;margin-top:6px"><a href="${t.detail_url}" target="_blank" style="color:var(--accent)">🔗 查看种子详情页</a></div>` : ''}
            </div>
        `, `
            ${t.status !== 'downloaded' ? `<button class="btn btn-success" onclick="downloadTorrent(${t.id});closeModal()">📥 下载</button>` : ''}
            ${t.tmdb_id ? `<button class="btn btn-ghost" onclick="subscribeTorrent(${t.id})">📺 订阅</button>` : ''}
            <button class="btn btn-ghost" onclick="closeModal()">关闭</button>
        `);
    } catch (e) {
        showToast('获取种子详情失败', 'error');
    }
}

async function subscribeTorrent(id) {
    try {
        const data = await API.get(`/api/torrents/${id}/subscribe-data`);
        if (data.error) { showToast(data.error, 'error'); return; }
        selectTmdbResult(data);
    } catch (e) {
        showToast('获取订阅信息失败', 'error');
    }
}

// ==================== RSS 源管理 ====================
async function loadSources() {
    try {
        const sources = await API.get('/api/rss-sources');
        const tbody = document.getElementById('rss-tbody');

        if (sources.length === 0) {
            tbody.innerHTML = '<tr><td colspan="6" class="empty-state">暂无 RSS 源，点击"添加源"开始</td></tr>';
            return;
        }

        tbody.innerHTML = sources.map(s => `
            <tr>
                <td><strong>${escapeHtml(s.name)}</strong></td>
                <td>${escapeHtml(s.site_name || '-')}</td>
                <td style="max-width:250px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap" title="${escapeHtml(s.url)}">${escapeHtml(s.url)}</td>
                <td>
                    <label class="toggle">
                        <input type="checkbox" ${s.enabled ? 'checked' : ''} onchange="toggleSource(${s.id}, this.checked)">
                        <span class="toggle-slider"></span>
                    </label>
                </td>
                <td style="font-size:0.78rem;color:var(--text-tertiary)">${s.refresh_interval ? s.refresh_interval + ' 分钟' : '全局'}</td>
                <td style="font-size:0.78rem;color:var(--text-tertiary)">${s.last_refresh ? formatTime(s.last_refresh) : '从未'}</td>
                <td>
                    <button class="btn btn-ghost btn-sm" onclick="editSource(${s.id}, '${escapeAttr(s.name)}', '${escapeAttr(s.site_name || '')}', '${escapeAttr(s.url)}', ${s.refresh_interval || 0})">✏️</button>
                    <button class="btn btn-ghost btn-sm" onclick="refreshSource(${s.id})">🔄</button>
                    <button class="btn btn-ghost btn-sm" onclick="deleteSource(${s.id})" style="color:var(--danger)">🗑</button>
                </td>
            </tr>
        `).join('');
    } catch (e) {
        console.error('加载 RSS 源失败:', e);
    }
}

function showAddSourceModal() {
    showModal('添加 RSS 源', `
        <div class="form-group">
            <label class="form-label">名称</label>
            <input class="form-input" id="add-src-name" placeholder="例: Audiences 电影">
        </div>
        <div class="form-group">
            <label class="form-label">站点名称</label>
            <input class="form-input" id="add-src-site" placeholder="例: Audiences">
        </div>
        <div class="form-group">
            <label class="form-label">RSS URL</label>
            <input class="form-input" id="add-src-url" placeholder="https://...">
        </div>
        <div class="form-group">
            <label class="form-label">刷新间隔 (分钟，0 = 使用全局)</label>
            <input class="form-input" id="add-src-interval" type="number" min="0" value="0" placeholder="0">
        </div>
    `, `
        <button class="btn btn-ghost" onclick="closeModal()">取消</button>
        <button class="btn btn-primary" onclick="doAddSource()">添加</button>
    `);
}

async function doAddSource() {
    const name = document.getElementById('add-src-name').value.trim();
    const url = document.getElementById('add-src-url').value.trim();
    const site_name = document.getElementById('add-src-site').value.trim();
    const refresh_interval = parseInt(document.getElementById('add-src-interval')?.value || '0') || 0;

    if (!name || !url) { showToast('名称和 URL 不能为空', 'error'); return; }

    try {
        const res = await API.post('/api/rss-sources', { name, url, site_name, refresh_interval });
        showToast(res.message || '添加成功', 'success');
        closeModal();
        loadSources();
    } catch (e) {
        showToast('添加失败', 'error');
    }
}

function editSource(id, name, site_name, url, interval) {
    showModal('编辑 RSS 源', `
        <div class="form-group">
            <label class="form-label">名称</label>
            <input class="form-input" id="edit-src-name" value="${escapeHtml(name)}">
        </div>
        <div class="form-group">
            <label class="form-label">站点名称</label>
            <input class="form-input" id="edit-src-site" value="${escapeHtml(site_name)}">
        </div>
        <div class="form-group">
            <label class="form-label">RSS URL</label>
            <input class="form-input" id="edit-src-url" value="${escapeHtml(url)}">
        </div>
        <div class="form-group">
            <label class="form-label">刷新间隔 (分钟, 0 = 使用全局)</label>
            <input class="form-input" id="edit-src-interval" type="number" min="0" value="${interval}">
        </div>
    `, `
        <button class="btn btn-ghost" onclick="closeModal()">取消</button>
        <button class="btn btn-primary" onclick="doEditSource(${id})">保存</button>
    `);
}

async function doEditSource(id) {
    const name = document.getElementById('edit-src-name').value.trim();
    const site_name = document.getElementById('edit-src-site').value.trim();
    const url = document.getElementById('edit-src-url').value.trim();
    const refresh_interval = parseInt(document.getElementById('edit-src-interval')?.value || '0') || 0;
    if (!name || !url) { showToast('名称和 URL 不能为空', 'error'); return; }
    try {
        const res = await API.put(`/api/rss-sources/${id}`, { name, site_name, url, refresh_interval });
        showToast(res.message || '保存成功', 'success');
        closeModal();
        loadSources();
    } catch (e) {
        showToast('保存失败', 'error');
    }
}

async function toggleSource(id, enabled) {
    await API.put(`/api/rss-sources/${id}`, { enabled: enabled ? 1 : 0 });
}

async function refreshSource(id) {
    try {
        showToast('正在刷新…', 'info');
        const res = await API.post(`/api/rss-sources/${id}/refresh`);
        showToast(res.message, 'success');
        loadSources();
    } catch (e) {
        showToast('刷新失败', 'error');
    }
}

async function refreshAllSources() {
    try {
        showToast('正在刷新全部源…', 'info');
        const res = await API.post('/api/rss-sources/refresh-all');
        showToast(res.message, 'success');
        if (currentPage === 'dashboard') loadDashboard();
    } catch (e) {
        showToast('刷新失败', 'error');
    }
}

async function deleteSource(id) {
    if (!confirm('确认删除此 RSS 源？')) return;
    try {
        await API.del(`/api/rss-sources/${id}`);
        showToast('已删除', 'info');
        loadSources();
    } catch (e) {
        showToast('删除失败', 'error');
    }
}

// ==================== 自动规则 ====================
async function loadRules() {
    try {
        const rules = await API.get('/api/rules');
        const tbody = document.getElementById('rules-tbody');

        if (rules.length === 0) {
            tbody.innerHTML = '<tr><td colspan="7" class="empty-state">暂无规则，点击"添加规则"创建</td></tr>';
            return;
        }

        tbody.innerHTML = rules.map(r => `
            <tr>
                <td><strong>${escapeHtml(r.name)}</strong></td>
                <td>${escapeHtml(r.keyword || '-')}</td>
                <td>${r.min_rating > 0 ? '≥ ' + r.min_rating : '-'}</td>
                <td>${escapeHtml(r.resolution_filter || '-')}</td>
                <td>${r.media_type_filter ? (r.media_type_filter === 'movie' ? '电影' : '剧集') : '全部'}</td>
                <td>
                    <label class="toggle">
                        <input type="checkbox" ${r.enabled ? 'checked' : ''} onchange="toggleRule(${r.id}, this.checked)">
                        <span class="toggle-slider"></span>
                    </label>
                </td>
                <td>
                    <button class="btn btn-ghost btn-sm" onclick="editRule(${r.id})">✏️</button>
                    <button class="btn btn-ghost btn-sm" onclick="deleteRule(${r.id})" style="color:var(--danger)">🗑</button>
                </td>
            </tr>
        `).join('');
    } catch (e) {
        console.error('加载规则失败:', e);
    }
}

function showAddRuleModal() {
    // 先获取 RSS 源列表
    API.get('/api/rss-sources').then(sources => {
        const sourceCheckboxes = sources.map(s =>
            `<label style="display:flex;align-items:center;gap:6px;font-size:0.82rem">
                <input type="checkbox" class="rule-source-cb" value="${s.id}"> ${escapeHtml(s.name)}
            </label>`
        ).join('');

        showModal('添加自动规则', `
            <div class="form-group">
                <label class="form-label">规则名称</label>
                <input class="form-input" id="add-rule-name" placeholder="例: 高分电影自动下载">
            </div>
            <div class="form-group">
                <label class="form-label">关键词（逗号分隔，留空 = 全部）</label>
                <input class="form-input" id="add-rule-keyword" placeholder="例: REMUX,BluRay">
            </div>
            <div class="form-group">
                <label class="form-label">RSS 源筛选（不选 = 全部）</label>
                <div style="display:flex;flex-wrap:wrap;gap:8px 16px;padding:6px 0">
                    ${sourceCheckboxes || '<span style="color:var(--text-tertiary);font-size:0.82rem">暂无 RSS 源</span>'}
                </div>
            </div>
            <div class="form-row">
                <div class="form-group">
                    <label class="form-label">最低评分</label>
                    <input class="form-input" id="add-rule-rating" type="number" step="0.1" min="0" max="10" placeholder="7.0">
                </div>
                <div class="form-group">
                    <label class="form-label">媒体类型</label>
                    <select class="form-select" id="add-rule-type">
                        <option value="">全部</option>
                        <option value="movie">电影</option>
                        <option value="tv">剧集</option>
                    </select>
                </div>
            </div>
            <div class="form-group">
                <label class="form-label">分辨率（逗号分隔）</label>
                <input class="form-input" id="add-rule-res" placeholder="例: 2160p,1080p">
            </div>
            <div class="form-row">
                <div class="form-group">
                    <label class="form-label">种子大小 ≥ (GB)</label>
                    <input class="form-input" id="add-rule-size-min" type="number" step="0.1" min="0" placeholder="0">
                </div>
                <div class="form-group">
                    <label class="form-label">种子大小 ≤ (GB)</label>
                    <input class="form-input" id="add-rule-size-max" type="number" step="0.1" min="0" placeholder="0 = 不限">
                </div>
            </div>
            <div class="form-row">
                <div class="form-group">
                    <label class="form-label">qB 保存路径</label>
                    <input class="form-input" id="add-rule-path" placeholder="/downloads/movies">
                </div>
                <div class="form-group">
                    <label class="form-label">qB 分类</label>
                    <input class="form-input" id="add-rule-cat" placeholder="PT">
                </div>
            </div>
        `, `
            <button class="btn btn-ghost" onclick="closeModal()">取消</button>
            <button class="btn btn-primary" onclick="doAddRule()">添加</button>
        `);
    });
}

async function doAddRule() {
    const name = document.getElementById('add-rule-name').value.trim();
    if (!name) { showToast('规则名称不能为空', 'error'); return; }

    // 获取选中的 RSS 源 ID
    const sourceCbs = document.querySelectorAll('.rule-source-cb:checked');
    const sourceIds = Array.from(sourceCbs).map(cb => cb.value).join(',');

    try {
        const res = await API.post('/api/rules', {
            name,
            keyword: document.getElementById('add-rule-keyword').value,
            min_rating: parseFloat(document.getElementById('add-rule-rating').value) || 0,
            media_type_filter: document.getElementById('add-rule-type').value,
            resolution_filter: document.getElementById('add-rule-res').value,
            source_id_filter: sourceIds,
            size_min: parseFloat(document.getElementById('add-rule-size-min').value) || 0,
            size_max: parseFloat(document.getElementById('add-rule-size-max').value) || 0,
            save_path: document.getElementById('add-rule-path').value,
            qb_category: document.getElementById('add-rule-cat').value,
        });
        showToast(res.message || '添加成功', 'success');
        closeModal();
        loadRules();
    } catch (e) {
        showToast('添加失败', 'error');
    }
}

async function toggleRule(id, enabled) {
    await API.put(`/api/rules/${id}`, { enabled: enabled ? 1 : 0 });
}

async function deleteRule(id) {
    if (!confirm('确认删除此规则？')) return;
    try {
        await API.del(`/api/rules/${id}`);
        showToast('已删除', 'info');
        loadRules();
    } catch (e) {
        showToast('删除失败', 'error');
    }
}

function editRule(id) {
    // 获取规则数据和 RSS 源列表
    Promise.all([
        API.get('/api/rules'),
        API.get('/api/rss-sources'),
    ]).then(([rules, sources]) => {
        const r = rules.find(x => x.id === id);
        if (!r) return;

        const selectedSourceIds = r.source_id_filter ? r.source_id_filter.split(',').map(s => s.trim()) : [];
        const sourceCheckboxes = sources.map(s =>
            `<label style="display:flex;align-items:center;gap:6px;font-size:0.82rem">
                <input type="checkbox" class="edit-rule-source-cb" value="${s.id}" ${selectedSourceIds.includes(String(s.id)) ? 'checked' : ''}> ${escapeHtml(s.name)}
            </label>`
        ).join('');

        showModal('编辑自动规则', `
            <div class="form-group">
                <label class="form-label">规则名称</label>
                <input class="form-input" id="edit-rule-name" value="${escapeHtml(r.name)}">
            </div>
            <div class="form-group">
                <label class="form-label">关键词（逗号分隔，留空 = 全部）</label>
                <input class="form-input" id="edit-rule-keyword" value="${escapeHtml(r.keyword || '')}">
            </div>
            <div class="form-group">
                <label class="form-label">RSS 源筛选（不选 = 全部）</label>
                <div style="display:flex;flex-wrap:wrap;gap:8px 16px;padding:6px 0">
                    ${sourceCheckboxes || '<span style="color:var(--text-tertiary);font-size:0.82rem">暂无 RSS 源</span>'}
                </div>
            </div>
            <div class="form-row">
                <div class="form-group">
                    <label class="form-label">最低评分</label>
                    <input class="form-input" id="edit-rule-rating" type="number" step="0.1" min="0" max="10" value="${r.min_rating || ''}">
                </div>
                <div class="form-group">
                    <label class="form-label">媒体类型</label>
                    <select class="form-select" id="edit-rule-type">
                        <option value="" ${!r.media_type_filter ? 'selected' : ''}>全部</option>
                        <option value="movie" ${r.media_type_filter === 'movie' ? 'selected' : ''}>电影</option>
                        <option value="tv" ${r.media_type_filter === 'tv' ? 'selected' : ''}>剧集</option>
                    </select>
                </div>
            </div>
            <div class="form-group">
                <label class="form-label">分辨率（逗号分隔）</label>
                <input class="form-input" id="edit-rule-res" value="${escapeHtml(r.resolution_filter || '')}">
            </div>
            <div class="form-row">
                <div class="form-group">
                    <label class="form-label">种子大小 ≥ (GB)</label>
                    <input class="form-input" id="edit-rule-size-min" type="number" step="0.1" min="0" value="${r.size_min || ''}">
                </div>
                <div class="form-group">
                    <label class="form-label">种子大小 ≤ (GB)</label>
                    <input class="form-input" id="edit-rule-size-max" type="number" step="0.1" min="0" value="${r.size_max || ''}" placeholder="0 = 不限">
                </div>
            </div>
            <div class="form-row">
                <div class="form-group">
                    <label class="form-label">qB 保存路径</label>
                    <input class="form-input" id="edit-rule-path" value="${escapeHtml(r.save_path || '')}">
                </div>
                <div class="form-group">
                    <label class="form-label">qB 分类</label>
                    <input class="form-input" id="edit-rule-cat" value="${escapeHtml(r.qb_category || '')}">
                </div>
            </div>
        `, `
            <button class="btn btn-ghost" onclick="closeModal()">取消</button>
            <button class="btn btn-primary" onclick="doEditRule(${id})">💾 保存</button>
        `);
    });
}

async function doEditRule(id) {
    const name = document.getElementById('edit-rule-name').value.trim();
    if (!name) { showToast('规则名称不能为空', 'error'); return; }

    const sourceCbs = document.querySelectorAll('.edit-rule-source-cb:checked');
    const sourceIds = Array.from(sourceCbs).map(cb => cb.value).join(',');

    try {
        const res = await API.put(`/api/rules/${id}`, {
            name,
            keyword: document.getElementById('edit-rule-keyword').value,
            min_rating: parseFloat(document.getElementById('edit-rule-rating').value) || 0,
            media_type_filter: document.getElementById('edit-rule-type').value,
            resolution_filter: document.getElementById('edit-rule-res').value,
            source_id_filter: sourceIds,
            size_min: parseFloat(document.getElementById('edit-rule-size-min').value) || 0,
            size_max: parseFloat(document.getElementById('edit-rule-size-max').value) || 0,
            save_path: document.getElementById('edit-rule-path').value,
            qb_category: document.getElementById('edit-rule-cat').value,
        });
        showToast(res.message || '保存成功', 'success');
        closeModal();
        loadRules();
    } catch (e) {
        showToast('保存失败', 'error');
    }
}

async function checkRules() {
    try {
        showToast('正在检查规则…', 'info');
        const res = await API.post('/api/rules/check');
        showToast(res.message, 'success');
    } catch (e) {
        showToast('检查失败', 'error');
    }
}

// ==================== 设置 ====================
async function loadSettings() {
    try {
        const s = await API.get('/api/settings');
        document.getElementById('set-tmdb-key').value = s.tmdb_api_key || '';
        document.getElementById('set-tmdb-lang').value = s.tmdb_language || 'zh-CN';
        document.getElementById('set-interval').value = s.rss_refresh_interval || 300;
        document.getElementById('set-auto-identify').checked = s.auto_identify === '1';

        // 安全设置
        document.getElementById('set-auth-username').value = s.auth_username || '';
        document.getElementById('set-auth-password').value = '';
        document.getElementById('set-auth-passkey').value = s.auth_passkey || '';

        // Telegram Bot
        document.getElementById('set-tg-enabled').checked = s.tg_enabled === '1';
        document.getElementById('set-tg-token').value = s.tg_bot_token || '';
        document.getElementById('set-tg-chat-id').value = s.tg_chat_id || '';
        document.getElementById('set-tg-rss-success').checked = s.tg_notify_rss_success !== '0';
        document.getElementById('set-tg-rss-fail').checked = s.tg_notify_rss_fail !== '0';
        document.getElementById('set-tg-sub-success').checked = s.tg_notify_sub_success !== '0';
        document.getElementById('set-tg-sub-fail').checked = s.tg_notify_sub_fail !== '0';
        document.getElementById('set-tg-rule-success').checked = s.tg_notify_rule_success !== '0';
        document.getElementById('set-tg-rule-fail').checked = s.tg_notify_rule_fail !== '0';

        // WebDAV
        document.getElementById('set-webdav-enabled').checked = s.webdav_enabled === '1';
        document.getElementById('set-webdav-url').value = s.webdav_url || '';
        document.getElementById('set-webdav-username').value = s.webdav_username || '';
        document.getElementById('set-webdav-password').value = s.webdav_password || '';
        document.getElementById('set-webdav-path').value = s.webdav_path || '/';
        document.getElementById('set-webdav-interval').value = s.webdav_interval || 60;

        // Emby 去重
        document.getElementById('set-emby-dedup').checked = s.emby_dedup_enabled === '1';
        document.getElementById('set-emby-host').value = s.emby_host || '';
        document.getElementById('set-emby-api-key').value = s.emby_api_key || '';

        // 订阅默认模板
        document.getElementById('set-sub-resolution').value = s.sub_default_resolution || '';
        document.getElementById('set-sub-codec').value = s.sub_default_codec || '';
        document.getElementById('set-sub-source').value = s.sub_default_source || '';
        document.getElementById('set-sub-group').value = s.sub_default_group || '';
        document.getElementById('set-sub-site').value = s.sub_default_site || '';
        document.getElementById('set-sub-save-path').value = s.sub_default_save_path || '';
        document.getElementById('set-sub-qb-category').value = s.sub_default_qb_category || '';

        // 加载下载器列表
        loadQbClients();

        // 加载辅助识别规则
        loadIdentifyRules();
    } catch (e) {
        console.error('加载设置失败:', e);
    }
}

async function saveSettings() {
    try {
        await API.post('/api/settings', {
            tmdb_api_key: document.getElementById('set-tmdb-key').value,
            tmdb_language: document.getElementById('set-tmdb-lang').value,
            rss_refresh_interval: document.getElementById('set-interval').value,
            auto_identify: document.getElementById('set-auto-identify').checked ? '1' : '0',
            auth_username: document.getElementById('set-auth-username').value,
            auth_password: document.getElementById('set-auth-password').value,
            // Telegram Bot
            tg_enabled: document.getElementById('set-tg-enabled').checked ? '1' : '0',
            tg_bot_token: document.getElementById('set-tg-token').value,
            tg_chat_id: document.getElementById('set-tg-chat-id').value,
            tg_notify_rss_success: document.getElementById('set-tg-rss-success').checked ? '1' : '0',
            tg_notify_rss_fail: document.getElementById('set-tg-rss-fail').checked ? '1' : '0',
            tg_notify_sub_success: document.getElementById('set-tg-sub-success').checked ? '1' : '0',
            tg_notify_sub_fail: document.getElementById('set-tg-sub-fail').checked ? '1' : '0',
            tg_notify_rule_success: document.getElementById('set-tg-rule-success').checked ? '1' : '0',
            tg_notify_rule_fail: document.getElementById('set-tg-rule-fail').checked ? '1' : '0',
            // WebDAV
            webdav_enabled: document.getElementById('set-webdav-enabled').checked ? '1' : '0',
            webdav_url: document.getElementById('set-webdav-url').value,
            webdav_username: document.getElementById('set-webdav-username').value,
            webdav_password: document.getElementById('set-webdav-password').value,
            webdav_path: document.getElementById('set-webdav-path').value,
            webdav_interval: document.getElementById('set-webdav-interval').value,
            // Emby 去重
            emby_dedup_enabled: document.getElementById('set-emby-dedup').checked ? '1' : '0',
            emby_host: document.getElementById('set-emby-host').value,
            emby_api_key: document.getElementById('set-emby-api-key').value,
            // 订阅默认模板
            sub_default_resolution: document.getElementById('set-sub-resolution').value,
            sub_default_codec: document.getElementById('set-sub-codec').value,
            sub_default_source: document.getElementById('set-sub-source').value,
            sub_default_group: document.getElementById('set-sub-group').value,
            sub_default_site: document.getElementById('set-sub-site').value,
            sub_default_save_path: document.getElementById('set-sub-save-path').value,
            sub_default_qb_category: document.getElementById('set-sub-qb-category').value,
        });
        showToast('设置已保存', 'success');
    } catch (e) {
        showToast('保存失败', 'error');
    }
}

// ==================== 配置备份 ====================
function exportConfig() {
    const a = document.createElement('a');
    a.href = '/api/config/export';
    a.download = 'pt-rss-config.json';
    a.click();
    showToast('配置已导出', 'success');
}

async function importConfig(fileInput) {
    const file = fileInput.files[0];
    if (!file) return;

    if (!confirm('导入配置将覆盖现有设置（不包含种子列表），确认继续？')) {
        fileInput.value = '';
        return;
    }

    const formData = new FormData();
    formData.append('file', file);

    try {
        const resp = await fetch('/api/config/import', {
            method: 'POST',
            body: formData,
        });
        const res = await resp.json();
        if (resp.ok) {
            showToast(res.message || '导入成功', 'success');
            loadSettings();
        } else {
            showToast(res.error || '导入失败', 'error');
        }
    } catch (e) {
        showToast('导入失败', 'error');
    }
    fileInput.value = '';
}

async function testWebdav() {
    const el = document.getElementById('webdav-test-result');
    el.innerHTML = '<div class="spinner" style="margin:8px 0"></div>';
    try {
        const res = await API.post('/api/config/webdav-test');
        el.innerHTML = `<div class="test-result ${res.success ? 'success' : 'error'}">${res.message}</div>`;
    } catch (e) {
        el.innerHTML = '<div class="test-result error">测试失败</div>';
    }
}

async function manualWebdavBackup() {
    try {
        showToast('正在备份…', 'info');
        const res = await API.post('/api/config/webdav-backup');
        showToast(res.message || ("res.success ? '备份成功' : '备份失败'"), res.success ? 'success' : 'error');
    } catch (e) {
        showToast('备份失败', 'error');
    }
}

async function importFromWebdav() {
    if (!confirm('从 WebDAV 下载备份并导入？这将覆盖现有设置。')) return;
    try {
        showToast('正在从 WebDAV 下载备份…', 'info');
        const res = await API.post('/api/config/webdav-import');
        showToast(res.message || (res.success ? '导入成功' : '导入失败'), res.success ? 'success' : 'error');
        if (res.success) loadSettings();
    } catch (e) {
        showToast('导入失败', 'error');
    }
}

async function regeneratePasskey() {
    if (!confirm('确认重新生成通行密钥？旧密钥将立即失效。')) return;
    try {
        const res = await API.post('/api/settings/regenerate-passkey');
        document.getElementById('set-auth-passkey').value = res.passkey;
        showToast('通行密钥已重新生成', 'success');
    } catch (e) {
        showToast('生成失败', 'error');
    }
}

async function testTmdb() {
    const key = document.getElementById('set-tmdb-key').value;
    const el = document.getElementById('tmdb-test-result');
    el.innerHTML = '<div class="spinner" style="margin:8px 0"></div>';

    try {
        const res = await API.post('/api/settings/test-tmdb', { api_key: key });
        el.innerHTML = `<div class="test-result ${res.success ? 'success' : 'error'}">${res.message}</div>`;
    } catch (e) {
        el.innerHTML = '<div class="test-result error">请求失败</div>';
    }
}


// ==================== 辅助识别规则管理 ====================
async function loadIdentifyRules() {
    try {
        const rules = await API.get('/api/identify-rules');
        const container = document.getElementById('identify-rules-list');
        if (!container) return;

        if (rules.length === 0) {
            container.innerHTML = '<div style="font-size:0.82rem;color:var(--text-tertiary);padding:8px">暂无规则</div>';
            return;
        }

        container.innerHTML = rules.map(r => `
            <div class="glass-card" style="padding:10px 14px;margin-bottom:6px;display:flex;align-items:center;gap:12px">
                <code style="font-size:0.82rem;flex:1;color:var(--text-secondary)">${escapeHtml(r.pattern)}</code>
                <span style="color:var(--text-tertiary);font-size:0.78rem">→</span>
                <code style="font-size:0.82rem;flex:1;color:var(--accent)">${escapeHtml(r.replacement) || '(空)'}</code>
                <button class="btn btn-ghost btn-sm" onclick="deleteIdentifyRule(${r.id})" style="color:var(--danger);flex-shrink:0">🗑</button>
            </div>
        `).join('');
    } catch (e) {
        console.error('加载辅助识别规则失败:', e);
    }
}

async function addIdentifyRule() {
    const pattern = document.getElementById('add-ir-pattern')?.value?.trim();
    const replacement = document.getElementById('add-ir-replacement')?.value?.trim() || '';
    if (!pattern) { showToast('匹配文本不能为空', 'error'); return; }

    try {
        const res = await API.post('/api/identify-rules', { pattern, replacement });
        showToast(res.message || '添加成功', 'success');
        document.getElementById('add-ir-pattern').value = '';
        document.getElementById('add-ir-replacement').value = '';
        loadIdentifyRules();
    } catch (e) {
        showToast('添加失败', 'error');
    }
}

async function deleteIdentifyRule(id) {
    if (!confirm('确认删除此辅助识别规则？')) return;
    try {
        await API.del(`/api/identify-rules/${id}`);
        showToast('规则已删除', 'info');
        loadIdentifyRules();
    } catch (e) {
        showToast('删除失败', 'error');
    }
}


// ==================== qB 下载器管理 ====================
async function loadQbClients() {
    try {
        const clients = await API.get('/api/qb-clients');
        const container = document.getElementById('qb-clients-list');
        if (!container) return;

        if (clients.length === 0) {
            container.innerHTML = '<div class="empty-state" style="padding:16px"><p>暂无下载器</p></div>';
            return;
        }

        container.innerHTML = clients.map(c => {
            const sizeInfo = [];
            if (c.size_min > 0) sizeInfo.push(`≥ ${c.size_min} GB`);
            if (c.size_max > 0) sizeInfo.push(`≤ ${c.size_max} GB`);
            const sizeText = sizeInfo.length > 0 ? ` · 📏 ${sizeInfo.join(', ')}` : '';
            return `
            <div class="glass-card" style="padding:16px;margin-bottom:10px;border-left:3px solid ${c.is_default ? 'var(--accent)' : 'transparent'}">
                <div style="display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap">
                    <div style="flex:1;min-width:200px">
                        <div style="font-weight:600;display:flex;align-items:center;gap:8px">
                            ${c.name}
                            ${c.is_default ? '<span class="status-badge status-downloaded" style="font-size:0.7rem">默认</span>' : ''}
                        </div>
                        <div style="font-size:0.78rem;color:var(--text-tertiary);margin-top:4px">${c.url} · ${c.username}${sizeText}</div>
                    </div>
                    <div style="display:flex;gap:6px;flex-shrink:0">
                        <button class="btn btn-ghost btn-sm" onclick="testQbClient(${c.id}, '${escapeAttr(c.url)}', '${escapeAttr(c.username)}')">🔗 测试</button>
                        ${!c.is_default ? `<button class="btn btn-ghost btn-sm" onclick="setQbDefault(${c.id})">⭐ 设为默认</button>` : ''}
                        <button class="btn btn-ghost btn-sm" onclick="editQbClient(${c.id})">✏️</button>
                        <button class="btn btn-ghost btn-sm" onclick="deleteQbClient(${c.id})" style="color:var(--danger)">🗑</button>
                    </div>
                </div>
                <div id="qb-test-${c.id}" style="margin-top:6px"></div>
            </div>
        `;
        }).join('');
    } catch (e) {
        console.error('加载下载器列表失败:', e);
    }
}

function showAddQbModal() {
    showModal('添加下载器', `
        <div class="form-group">
            <label class="form-label">名称</label>
            <input class="form-input" id="qb-name" placeholder="例: 主下载器">
        </div>
        <div class="form-group">
            <label class="form-label">地址</label>
            <input class="form-input" id="qb-url" placeholder="http://127.0.0.1:8080">
        </div>
        <div class="form-row">
            <div class="form-group">
                <label class="form-label">用户名</label>
                <input class="form-input" id="qb-user" value="admin">
            </div>
            <div class="form-group">
                <label class="form-label">密码</label>
                <input class="form-input" id="qb-pass" type="password" placeholder="密码">
            </div>
        </div>
        <div class="form-row">
            <div class="form-group">
                <label class="form-label">种子大小 ≥ (GB)</label>
                <input class="form-input" id="qb-size-min" type="number" step="0.1" min="0" placeholder="0 = 不限">
            </div>
            <div class="form-group">
                <label class="form-label">种子大小 ≤ (GB)</label>
                <input class="form-input" id="qb-size-max" type="number" step="0.1" min="0" placeholder="0 = 不限">
            </div>
        </div>
        <div class="form-group" style="display:flex;align-items:center;gap:8px">
            <label class="toggle">
                <input type="checkbox" id="qb-default">
                <span class="toggle-slider"></span>
            </label>
            <span>设为默认下载器</span>
        </div>
    `, `
        <button class="btn btn-ghost" onclick="closeModal()">取消</button>
        <button class="btn btn-primary" onclick="doAddQbClient()">添加</button>
    `);
}

async function doAddQbClient() {
    const name = document.getElementById('qb-name').value.trim();
    const url = document.getElementById('qb-url').value.trim();
    if (!name || !url) { showToast('名称和地址不能为空', 'error'); return; }

    try {
        const res = await API.post('/api/qb-clients', {
            name,
            url,
            username: document.getElementById('qb-user').value,
            password: document.getElementById('qb-pass').value,
            is_default: document.getElementById('qb-default').checked,
            size_min: parseFloat(document.getElementById('qb-size-min').value) || 0,
            size_max: parseFloat(document.getElementById('qb-size-max').value) || 0,
        });
        showToast(res.message || '添加成功', 'success');
        closeModal();
        loadQbClients();
    } catch (e) {
        showToast('添加失败', 'error');
    }
}

function editQbClient(id) {
    API.get('/api/qb-clients').then(clients => {
        const c = clients.find(x => x.id === id);
        if (!c) return;

        showModal('编辑下载器', `
            <div class="form-group">
                <label class="form-label">名称</label>
                <input class="form-input" id="edit-qb-name" value="${escapeHtml(c.name)}">
            </div>
            <div class="form-group">
                <label class="form-label">地址</label>
                <input class="form-input" id="edit-qb-url" value="${escapeHtml(c.url)}">
            </div>
            <div class="form-row">
                <div class="form-group">
                    <label class="form-label">用户名</label>
                    <input class="form-input" id="edit-qb-user" value="${escapeHtml(c.username)}">
                </div>
                <div class="form-group">
                    <label class="form-label">密码（不修改留空）</label>
                    <input class="form-input" id="edit-qb-pass" type="password" placeholder="••••••••">
                </div>
            </div>
            <div class="form-row">
                <div class="form-group">
                    <label class="form-label">种子大小 ≥ (GB)</label>
                    <input class="form-input" id="edit-qb-size-min" type="number" step="0.1" min="0" value="${c.size_min || ''}" placeholder="0 = 不限">
                </div>
                <div class="form-group">
                    <label class="form-label">种子大小 ≤ (GB)</label>
                    <input class="form-input" id="edit-qb-size-max" type="number" step="0.1" min="0" value="${c.size_max || ''}" placeholder="0 = 不限">
                </div>
            </div>
            <div class="form-group" style="display:flex;align-items:center;gap:8px">
                <label class="toggle">
                    <input type="checkbox" id="edit-qb-default" ${c.is_default ? 'checked' : ''}>
                    <span class="toggle-slider"></span>
                </label>
                <span>设为默认下载器</span>
            </div>
        `, `
            <button class="btn btn-ghost" onclick="closeModal()">取消</button>
            <button class="btn btn-primary" onclick="doEditQbClient(${id})">💾 保存</button>
        `);
    });
}

async function doEditQbClient(id) {
    const data = {
        name: document.getElementById('edit-qb-name').value,
        url: document.getElementById('edit-qb-url').value,
        username: document.getElementById('edit-qb-user').value,
        size_min: parseFloat(document.getElementById('edit-qb-size-min').value) || 0,
        size_max: parseFloat(document.getElementById('edit-qb-size-max').value) || 0,
        is_default: document.getElementById('edit-qb-default').checked,
    };
    const pass = document.getElementById('edit-qb-pass').value;
    if (pass) data.password = pass;

    try {
        await API.put(`/api/qb-clients/${id}`, data);
        showToast('下载器已更新', 'success');
        closeModal();
        loadQbClients();
    } catch (e) {
        showToast('更新失败', 'error');
    }
}

async function setQbDefault(id) {
    try {
        await API.post(`/api/qb-clients/${id}/default`);
        showToast('已设为默认下载器', 'success');
        loadQbClients();
    } catch (e) {
        showToast('操作失败', 'error');
    }
}

async function deleteQbClient(id) {
    if (!confirm('确认删除此下载器？')) return;
    try {
        await API.del(`/api/qb-clients/${id}`);
        showToast('已删除', 'info');
        loadQbClients();
    } catch (e) {
        showToast('删除失败', 'error');
    }
}

async function testQbClient(id, url, username) {
    const el = document.getElementById(`qb-test-${id}`);
    if (!el) return;
    el.innerHTML = '<div class="spinner" style="margin:4px 0"></div>';

    try {
        const res = await API.post('/api/settings/test-qb', { client_id: id });
        el.innerHTML = `<div class="test-result ${res.success ? 'success' : 'error'}" style="margin:4px 0">${res.message}</div>`;
    } catch (e) {
        el.innerHTML = '<div class="test-result error" style="margin:4px 0">请求失败</div>';
    }
}


// ==================== 主题切换 ====================
function initTheme() {
    const saved = localStorage.getItem('pt-theme') || 'light';
    document.documentElement.setAttribute('data-theme', saved);
    updateThemeIcon();
}

function toggleTheme() {
    const current = document.documentElement.getAttribute('data-theme');
    const next = current === 'dark' ? 'light' : 'dark';
    document.documentElement.setAttribute('data-theme', next);
    localStorage.setItem('pt-theme', next);
    updateThemeIcon();
}

function updateThemeIcon() {
    const theme = document.documentElement.getAttribute('data-theme');
    const iconEl = document.getElementById('theme-icon');
    const textEl = document.getElementById('theme-text');
    if (iconEl) iconEl.textContent = theme === 'dark' ? '🌙' : '☀️';
    if (textEl) textEl.textContent = theme === 'dark' ? '亮色模式' : '暗色模式';
}


// ==================== 登出 ====================
async function doLogout() {
    if (!confirm('确认退出登录？')) return;
    try {
        await API.post('/api/auth/logout');
        window.location.href = '/login';
    } catch (e) {
        window.location.href = '/login';
    }
}


// ==================== 工具函数 ====================
function statusLabel(status) {
    const map = { new: '新增', identified: '已识别', unidentified: '未识别', downloaded: '已下载' };
    return map[status] || status;
}

function formatTime(str) {
    if (!str) return '';
    try {
        const d = new Date(str);
        if (isNaN(d.getTime())) return str;
        const now = new Date();
        const diff = (now - d) / 1000;
        if (diff < 60) return '刚刚';
        if (diff < 3600) return Math.floor(diff / 60) + ' 分钟前';
        if (diff < 86400) return Math.floor(diff / 3600) + ' 小时前';
        if (diff < 604800) return Math.floor(diff / 86400) + ' 天前';
        return d.toLocaleDateString('zh-CN');
    } catch {
        return str;
    }
}

function escapeHtml(str) {
    if (!str) return '';
    return str.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
}

function escapeAttr(str) {
    if (!str) return '';
    return str.replace(/'/g, "\\'").replace(/"/g, '\\"');
}

// ==================== 初始化 ====================
document.addEventListener('DOMContentLoaded', () => {
    initTheme();
    loadDashboard();
});
