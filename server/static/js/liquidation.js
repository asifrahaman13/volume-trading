let allData = [];

async function loadData() {
    const content = document.getElementById('content');
    content.innerHTML = '<div class="loading-spinner"><div class="spinner"></div></div>';

    try {
        const res = await fetchWithExchange('/api/volumeprofile/all');
        if (!res.ok) throw new Error('Failed to fetch');
        allData = await res.json();

        updateStats();
        renderCards();

        document.getElementById('status-text').textContent = 'Connected';
        document.getElementById('connection-status').classList.remove('offline');
    } catch (err) {
        console.error(err);
        document.getElementById('status-text').textContent = 'Offline';
        document.getElementById('connection-status').classList.add('offline');
        content.innerHTML = `
            <div class="empty-state">
                <div class="empty-state-icon">📡</div>
                <div>Unable to connect to Redis</div>
                <p style="margin-top: 0.5rem; font-size: 0.875rem;">
                    Make sure the volume profile service is running and Redis is accessible.
                </p>
            </div>
        `;
    }
}

function updateStats() {
    // For Volume Profile, direction is based on price relative to Value Area
    const bullish = allData.filter(d => getPriceContext(d) === 'below_va').length; // Below VA = bullish bias (looking for longs)
    const bearish = allData.filter(d => getPriceContext(d) === 'above_va').length; // Above VA = bearish bias (looking for shorts)
    const ranged = allData.filter(d => getPriceContext(d) === 'inside_va').length;
    const watchlist = allData.filter(d => d.has_watchlist).length;
    const inzone = allData.filter(d => isNearKeyLevel(d)).length;

    document.getElementById('total-count').textContent = allData.length;
    document.getElementById('watchlist-count').textContent = watchlist;
    document.getElementById('inzone-count').textContent = inzone;
    document.getElementById('bullish-count').textContent = bullish;
    document.getElementById('bearish-count').textContent = bearish;
    document.getElementById('ranged-count').textContent = ranged;
}

function getPriceContext(data) {
    // Use the pre-calculated price_relative_to_va field
    if (data.price_relative_to_va) {
        return data.price_relative_to_va;
    }
    // Fallback calculation
    const price = data.current_price || 0;
    if (price > data.vah) return 'above_va';
    if (price < data.val) return 'below_va';
    return 'inside_va';
}

function isNearKeyLevel(data) {
    const price = data.current_price || 0;
    if (price === 0) return false;
    
    // Check if price is within 0.5% of POC, VAH, or VAL
    const threshold = 0.005;
    const nearPOC = data.poc && Math.abs(price - data.poc) / price < threshold;
    const nearVAH = data.vah && Math.abs(price - data.vah) / price < threshold;
    const nearVAL = data.val && Math.abs(price - data.val) / price < threshold;
    
    return nearPOC || nearVAH || nearVAL;
}

function switchTab(tab) {
    document.getElementById('tab-all').classList.toggle('active', tab === 'all');
    document.getElementById('tab-watchlist').classList.toggle('active', tab === 'watchlist');
    document.getElementById('tab-inzone').classList.toggle('active', tab === 'inzone');
    renderCards();
}

function getDirection(data) {
    // Map price context to direction for display
    const context = getPriceContext(data);
    if (context === 'below_va') return 'bullish';  // Below VA = looking for longs
    if (context === 'above_va') return 'bearish';  // Above VA = looking for shorts
    return 'ranged';  // Inside VA = neutral/ranged
}

function renderCards() {
    const filter = document.getElementById('direction-filter').value;
    const search = document.getElementById('search-input').value.toUpperCase().trim();
    const watchlistOnly = document.getElementById('tab-watchlist').classList.contains('active');
    const inzoneOnly = document.getElementById('tab-inzone').classList.contains('active');
    const content = document.getElementById('content');

    let filtered = allData;

    if (watchlistOnly) {
        filtered = filtered.filter(d => d.has_watchlist);
    }
    
    if (inzoneOnly) {
        filtered = filtered.filter(d => isNearKeyLevel(d));
    }
    
    if (search) {
        filtered = filtered.filter(d => d.symbol && d.symbol.toUpperCase().includes(search));
    }
    
    if (filter) {
        filtered = filtered.filter(d => getDirection(d) === filter);
    }

    if (filtered.length === 0) {
        content.innerHTML = `
            <div class="empty-state">
                <div class="empty-state-icon">📭</div>
                <div>No volume profile data found</div>
            </div>
        `;
        return;
    }

    const html = `
        <div class="table-card">
        <table class="symbols-table">
            <thead>
                <tr>
                    <th>Symbol</th>
                    <th>Context</th>
                    <th>Price</th>
                    <th>POC</th>
                    <th>VAH</th>
                    <th>VAL</th>
                    <th>Volume Profiles</th>
                    <th>Actions</th>
                </tr>
            </thead>
            <tbody>
                ${filtered.map(data => renderRow(data)).join('')}
            </tbody>
        </table>
        </div>
    `;
    content.innerHTML = html;
}

function renderRow(data) {
    const direction = getDirection(data);
    const price = data.current_price || 0;
    const poc = data.poc || 0;
    const vah = data.vah || 0;
    const val = data.val || 0;
    const structureVPCount = data.structure_vp_count || 0;
    const bullishStructures = data.bullish_structures || 0;
    const bearishStructures = data.bearish_structures || 0;

    // Calculate distance from POC
    let pocDist = '--';
    if (poc > 0 && price > 0) {
        const dist = ((price - poc) / poc) * 100;
        pocDist = (dist >= 0 ? '+' : '') + dist.toFixed(2) + '%';
    }

    // Structure VP badge
    let vpBadge = '<span class="table-value" style="color: var(--text-muted);">0</span>';
    if (structureVPCount > 0) {
        vpBadge = `
            <span class="vp-count-badge">
                <span class="vp-total">${structureVPCount}</span>
                <span class="vp-breakdown">
                    <span class="vp-bullish" title="Bullish OB zones">↑${bullishStructures}</span>
                    <span class="vp-bearish" title="Bearish OB zones">↓${bearishStructures}</span>
                </span>
            </span>
        `;
    }

    // Context badge based on price position
    const context = getPriceContext(data);
    let contextLabel = 'In VA';
    let contextClass = 'ranged';
    if (context === 'above_va') {
        contextLabel = 'Above VA';
        contextClass = 'bearish';
    } else if (context === 'below_va') {
        contextLabel = 'Below VA';
        contextClass = 'bullish';
    }

    // Watchlist badge - show VP level type if in watchlist
    let watchlistBadge = '';
    if (data.has_watchlist && data.watchlist_entry) {
        watchlistBadge = `<span class="watchlist-badge" title="At ${data.watchlist_entry} level">${data.watchlist_entry}</span>`;
    }

    return `
        <tr>
            <td>
                <span class="symbol-name">${data.symbol}</span>
                ${watchlistBadge}
            </td>
            <td>
                <span class="direction-badge ${contextClass}">
                    ${context === 'above_va' ? '↑' : context === 'below_va' ? '↓' : '↔'}
                    ${contextLabel}
                </span>
            </td>
            <td><span class="table-value">${formatPrice(price)}</span></td>
            <td><span class="table-value" style="color: #facc15;">${formatPrice(poc)}</span></td>
            <td><span class="table-value negative">${formatPrice(vah)}</span></td>
            <td><span class="table-value positive">${formatPrice(val)}</span></td>
            <td>${vpBadge}</td>
            <td>
                <div class="table-actions">
                    <button class="btn-table" onclick="openChart('${data.symbol}')">Chart</button>
                    <button class="btn-table" onclick="showZones('${data.symbol}')">Details</button>
                </div>
            </td>
        </tr>
    `;
}

function formatPrice(price) {
    if (!price) return '--';
    if (price < 0.01) return price.toFixed(6);
    if (price < 1) return price.toFixed(4);
    if (price < 100) return price.toFixed(3);
    return price.toFixed(2);
}

function openChart(symbol) {
    window.location.href = `/chart?symbol=${symbol}`;
}

function showZones(symbol) {
    const data = allData.find(d => d.symbol === symbol);
    if (!data) return;

    const modal = document.getElementById('zones-modal');
    const title = document.getElementById('modal-title');
    const body = document.getElementById('modal-body');
    const currentPrice = data.current_price || 0;

    title.textContent = `${symbol} Volume Profile`;

    // Build Volume Profile details
    const hvns = data.hvns || [];
    const lvns = data.lvns || [];
    const tradingZones = data.trading_zones || [];

    body.innerHTML = `
        <div class="vp-details">
            <div class="vp-key-levels">
                <h4>Key Levels</h4>
                <div class="vp-level">
                    <span class="vp-label" style="color: #facc15;">POC</span>
                    <span class="vp-price">${formatPrice(data.poc)}</span>
                    <span class="vp-dist">${currentPrice > 0 ? ((currentPrice - data.poc) / data.poc * 100).toFixed(2) + '%' : '--'}</span>
                </div>
                <div class="vp-level">
                    <span class="vp-label" style="color: #ef4444;">VAH</span>
                    <span class="vp-price">${formatPrice(data.vah)}</span>
                    <span class="vp-dist">${currentPrice > 0 ? ((currentPrice - data.vah) / data.vah * 100).toFixed(2) + '%' : '--'}</span>
                </div>
                <div class="vp-level">
                    <span class="vp-label" style="color: #22c55e;">VAL</span>
                    <span class="vp-price">${formatPrice(data.val)}</span>
                    <span class="vp-dist">${currentPrice > 0 ? ((currentPrice - data.val) / data.val * 100).toFixed(2) + '%' : '--'}</span>
                </div>
            </div>
            
            ${hvns.length > 0 ? `
            <div class="vp-nodes">
                <h4>High Volume Nodes (${hvns.length})</h4>
                ${hvns.map(hvn => `
                    <div class="zone-item">
                        <div class="zone-header">
                            <span class="zone-type support">HVN</span>
                            <span class="zone-origin">${(hvn.volume_pct * 100).toFixed(1)}% vol</span>
                        </div>
                        <div class="zone-range">${formatPrice(hvn.low)} - ${formatPrice(hvn.high)}</div>
                    </div>
                `).join('')}
            </div>
            ` : ''}
            
            ${lvns.length > 0 ? `
            <div class="vp-nodes">
                <h4>Low Volume Nodes (${lvns.length})</h4>
                ${lvns.map(lvn => `
                    <div class="zone-item">
                        <div class="zone-header">
                            <span class="zone-type resistance">LVN</span>
                            <span class="zone-origin">${(lvn.volume_pct * 100).toFixed(2)}% vol</span>
                        </div>
                        <div class="zone-range">${formatPrice(lvn.low)} - ${formatPrice(lvn.high)}</div>
                    </div>
                `).join('')}
            </div>
            ` : ''}
            
            <div class="vp-stats">
                <h4>Statistics</h4>
                <div class="stat-row"><span>Session:</span><span>${data.session_type || 'Daily'}</span></div>
                <div class="stat-row"><span>Timeframe:</span><span>${data.timeframe || '5m'}</span></div>
                <div class="stat-row"><span>Candles Used:</span><span>${data.candles_used || '--'}</span></div>
                <div class="stat-row"><span>Price Levels:</span><span>${data.level_count || '--'}</span></div>
                <div class="stat-row"><span>Value Area %:</span><span>${data.value_area_pct ? (data.value_area_pct * 100).toFixed(1) + '%' : '70%'}</span></div>
            </div>
        </div>
    `;

    modal.classList.add('active');
}

function closeModal() {
    document.getElementById('zones-modal').classList.remove('active');
}

document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') closeModal();
});

document.getElementById('zones-modal').addEventListener('click', (e) => {
    if (e.target.classList.contains('modal-overlay')) closeModal();
});

document.getElementById('direction-filter').addEventListener('change', renderCards);
document.getElementById('search-input').addEventListener('input', renderCards);

document.addEventListener('DOMContentLoaded', async () => {
    await ExchangeManager.init();
    ExchangeManager.renderSelector('exchange-selector-container');
    loadData();
});
