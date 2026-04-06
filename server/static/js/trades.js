let allTrades = [];
let activeTrades = [];
let tradeStats = null;
let currentTab = 'history';

function switchTab(tab) {
    currentTab = tab;
    document.getElementById('tab-history').classList.toggle('active', tab === 'history');
    document.getElementById('tab-active').classList.toggle('active', tab === 'active');
    document.getElementById('result-filter').style.display = tab === 'history' ? 'block' : 'none';
    document.getElementById('stats-row').style.display = tab === 'history' ? 'flex' : 'none';
    renderTrades();
}

async function loadData() {
    const container = document.getElementById('trades-container');
    container.innerHTML = `
        <div class="empty-state">
            <div class="empty-state-icon">⏳</div>
            <div>Loading trades...</div>
        </div>
    `;

    try {
        const [historyRes, activeRes] = await Promise.all([
            fetchWithExchange('/api/trades/history'),
            fetchWithExchange('/api/trades')
        ]);

        if (historyRes.ok) {
            const data = await historyRes.json() || {};
            allTrades = data.trades || [];
            tradeStats = data.stats || null;
        }
        if (activeRes.ok) {
            activeTrades = await activeRes.json() || [];
        }

        updateStats();
        renderTrades();

        document.getElementById('status-text').textContent = 'Connected';
        document.getElementById('connection-status').classList.remove('offline');
    } catch (err) {
        console.error('Failed to load trades:', err);
        document.getElementById('status-text').textContent = 'Offline';
        document.getElementById('connection-status').classList.add('offline');
        container.innerHTML = `
            <div class="empty-state">
                <div class="empty-state-icon">⚠️</div>
                <div>Failed to load trades</div>
            </div>
        `;
    }
}

function updateStats() {
    if (!tradeStats) return;
    
    const partialText = tradeStats.partial_count > 0 ? ` (${tradeStats.partial_count} partial)` : '';
    document.getElementById('total-count').textContent = tradeStats.total_trades + partialText;
    document.getElementById('wins-count').textContent = tradeStats.wins;
    document.getElementById('losses-count').textContent = tradeStats.losses;
    document.getElementById('winrate').textContent = tradeStats.win_rate.toFixed(1) + '%';
    
    const pnlEl = document.getElementById('total-pnl');
    pnlEl.textContent = (tradeStats.net_pnl >= 0 ? '+' : '') + tradeStats.net_pnl.toFixed(2);
    pnlEl.parentElement.classList.toggle('profit', tradeStats.net_pnl >= 0);
    pnlEl.parentElement.classList.toggle('loss', tradeStats.net_pnl < 0);
    
    document.getElementById('total-fees').textContent = tradeStats.total_fees.toFixed(2);
}

function renderTrades() {
    const container = document.getElementById('trades-container');
    const filter = document.getElementById('result-filter').value;
    const search = document.getElementById('search-input').value.toUpperCase().trim();

    if (currentTab === 'active') {
        renderActiveTrades(container, search);
        return;
    }

    let filtered = allTrades;
    
    if (search) {
        filtered = filtered.filter(t => t.symbol && t.symbol.toUpperCase().includes(search));
    }
    
    if (filter) {
        filtered = filtered.filter(t => t.result === filter);
    }

    if (!filtered || filtered.length === 0) {
        container.innerHTML = `
            <div class="empty-state">
                <div class="empty-state-icon">📭</div>
                <div>No completed trades found</div>
            </div>
        `;
        return;
    }

    let html = `
        <table class="trades-table">
            <thead>
                <tr>
                    <th>Exit Time</th>
                    <th>Symbol</th>
                    <th>Side</th>
                    <th>Entry</th>
                    <th>Exit</th>
                    <th>Qty</th>
                    <th>PnL</th>
                    <th>Net PnL</th>
                    <th>Fees</th>
                    <th>Result</th>
                    <th>Exit Reason</th>
                    <th>Duration</th>
                </tr>
            </thead>
            <tbody>
    `;

    filtered.forEach(trade => {
        const exitTime = trade.exit_time ? new Date(trade.exit_time).toLocaleString() : '--';
        const sideClass = trade.side === 'LONG' ? 'side-long' : 'side-short';
        const pnlClass = trade.pnl >= 0 ? 'side-long' : 'side-short';
        const netPnlClass = trade.net_pnl >= 0 ? 'side-long' : 'side-short';
        const resultClass = trade.result === 'WIN' ? 'result-win' : 'result-loss';
        const partialBadge = trade.is_partial ? '<span class="partial-badge">PARTIAL</span>' : '';

        html += `
            <tr>
                <td class="mono">${exitTime}</td>
                <td><strong>${trade.symbol || '--'}</strong>${partialBadge}</td>
                <td class="${sideClass}">${trade.side}</td>
                <td class="mono">${formatPrice(trade.entry_price)}</td>
                <td class="mono">${formatPrice(trade.exit_price)}</td>
                <td class="mono">${formatQty(trade.quantity)}</td>
                <td class="mono ${pnlClass}">${trade.pnl >= 0 ? '+' : ''}${trade.pnl.toFixed(2)}</td>
                <td class="mono ${netPnlClass}">${trade.net_pnl >= 0 ? '+' : ''}${trade.net_pnl.toFixed(2)}</td>
                <td class="mono">${trade.fees.toFixed(3)}</td>
                <td><span class="result-badge ${resultClass}">${trade.result}</span></td>
                <td class="exit-badge">${trade.exit_reason}</td>
                <td class="mono">${trade.duration}</td>
            </tr>
        `;
    });

    html += '</tbody></table>';
    container.innerHTML = html;
}

function renderActiveTrades(container, search) {
    let filtered = activeTrades;
    
    if (search) {
        filtered = filtered.filter(t => {
            const symbol = t.symbol || t.pair || '';
            return symbol.toUpperCase().includes(search);
        });
    }
    
    if (!filtered || filtered.length === 0) {
        container.innerHTML = `
            <div class="empty-state">
                <div class="empty-state-icon">📭</div>
                <div>No active trades${search ? ' matching "' + search + '"' : ''}</div>
            </div>
        `;
        return;
    }

    let html = `
        <table class="trades-table">
            <thead>
                <tr>
                    <th>Time</th>
                    <th>Symbol</th>
                    <th>Direction</th>
                    <th>Entry</th>
                    <th>Quantity</th>
                    <th>Stop Loss</th>
                    <th>Take Profit</th>
                    <th>Zone Type</th>
                </tr>
            </thead>
            <tbody>
    `;

    filtered.forEach(trade => {
        const time = trade.created_at ? new Date(trade.created_at).toLocaleString() : '--';
        const direction = (trade.direction || trade.side || 'long').toLowerCase();
        const dirClass = direction === 'long' || direction === 'buy' ? 'side-long' : 'side-short';
        const dirLabel = direction === 'long' || direction === 'buy' ? 'LONG' : 'SHORT';

        html += `
            <tr>
                <td class="mono">${time}</td>
                <td><strong>${trade.symbol || trade.pair || '--'}</strong></td>
                <td class="${dirClass}">${dirLabel}</td>
                <td class="mono">${formatPrice(trade.entry)}</td>
                <td class="mono">${formatQty(trade.quantity)}</td>
                <td class="mono side-short">${formatPrice(trade.original_sl)}</td>
                <td class="mono side-long">${formatPrice(trade.original_tp)}</td>
                <td>${trade.entry_zone_type || '--'}</td>
            </tr>
        `;
    });

    html += '</tbody></table>';
    container.innerHTML = html;
}

function formatPrice(price) {
    if (!price) return '--';
    if (price < 0.0001) return price.toFixed(8);
    if (price < 0.01) return price.toFixed(6);
    if (price < 1) return price.toFixed(4);
    if (price < 100) return price.toFixed(3);
    return price.toFixed(2);
}

function formatQty(qty) {
    if (!qty) return '--';
    if (qty < 0.001) return qty.toFixed(6);
    if (qty < 1) return qty.toFixed(4);
    if (qty < 100) return qty.toFixed(2);
    return qty.toFixed(0);
}

document.getElementById('result-filter').addEventListener('change', renderTrades);
document.getElementById('search-input').addEventListener('input', renderTrades);

document.addEventListener('DOMContentLoaded', async () => {
    await ExchangeManager.init();
    ExchangeManager.renderSelector('exchange-selector-container');
    loadData();
});
