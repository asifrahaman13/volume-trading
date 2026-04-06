let totalUnrealizedPnL = 0;
let tickerPrices = {};
let positionHistory = [];
let fullStats = null;
let pnlBarChart, winLossChart, winLossCountChart, sessionChart;
let selectedTradeCount = 100;
let baseEquity = 0;

Chart.defaults.color = '#9ca3af';
Chart.defaults.borderColor = '#374151';

function setTradeCount(count) {
    document.querySelectorAll('.count-btn').forEach(btn => btn.classList.remove('active'));
    if (count === 'all') {
        selectedTradeCount = positionHistory.length;
        event.target.classList.add('active');
    } else {
        selectedTradeCount = count;
        document.querySelectorAll('.count-btn').forEach(btn => {
            if (btn.textContent === String(count)) btn.classList.add('active');
        });
    }
    document.getElementById('custom-count').value = '';
    updateChartsWithCount();
}

function setCustomCount() {
    const input = document.getElementById('custom-count');
    const val = parseInt(input.value);
    if (val && val > 0) {
        selectedTradeCount = val;
        document.querySelectorAll('.count-btn').forEach(btn => btn.classList.remove('active'));
        updateChartsWithCount();
    }
}

function updateChartsWithCount() {
    if (positionHistory.length === 0) return;
    const count = Math.min(selectedTradeCount, positionHistory.length);
    document.getElementById('trade-count-info').textContent = `Showing ${count} of ${positionHistory.length} positions`;
    loadTradeStats(count);
    renderCharts();
}

async function loadTicker() {
    try {
        const res = await fetchWithExchange('/api/ticker');
        if (res.ok) {
            tickerPrices = await res.json();
        }
    } catch (err) {
        console.error('Failed to load ticker:', err);
    }
}

function pairToSymbol(pair) {
    if (!pair) return '';
    return pair.replace('B-', '').replace('_', '');
}

async function loadAccountData() {
    try {
        const res = await fetchWithExchange('/api/account/balance');
        if (!res.ok) throw new Error('Failed to fetch');
        const data = await res.json();

        document.getElementById('available-balance').textContent = 
            formatNumber(data.available_balance_cross || data.available_wallet_balance || 0);
        
        baseEquity = parseFloat(data.total_account_equity || data.total_wallet_balance || 0);
        document.getElementById('total-equity').textContent = formatNumber(baseEquity);
        
        document.getElementById('margin-used').textContent = 
            formatNumber(data.total_initial_margin || 0);

        document.getElementById('status-text').textContent = 'Connected';
        document.getElementById('connection-status').classList.remove('offline');
    } catch (err) {
        console.error('Failed to load account data:', err);
        document.getElementById('status-text').textContent = 'Offline';
        document.getElementById('connection-status').classList.add('offline');
    }
}

async function loadTradeHistory() {
    try {
        const res = await fetchWithExchange('/api/trades/history');
        if (!res.ok) throw new Error('Failed to fetch');
        const data = await res.json() || {};
        
        positionHistory = data.positions || [];
        fullStats = data.stats || null;

        const count = Math.min(selectedTradeCount, positionHistory.length);
        document.getElementById('trade-count-info').textContent = `Showing ${count} of ${positionHistory.length} positions`;

        updateTradeStats();
        renderCharts();
    } catch (err) {
        console.error('Failed to load trade history:', err);
    }
}

async function loadTradeStats(count) {
    try {
        const res = await fetch(`/api/trades/history?count=${count}`);
        if (!res.ok) throw new Error('Failed to fetch');
        const data = await res.json() || {};
        
        fullStats = data.stats || null;
        updateTradeStats();
    } catch (err) {
        console.error('Failed to load trade stats:', err);
    }
}

function updateTradeStats() {
    if (!fullStats) return;

    document.getElementById('win-rate').textContent = fullStats.win_rate.toFixed(1) + '%';
    document.getElementById('win-loss-count').textContent = `${fullStats.wins} wins / ${fullStats.losses} losses`;

    const pnlEl = document.getElementById('realized-pnl');
    pnlEl.textContent = (fullStats.net_pnl >= 0 ? '+' : '') + fullStats.net_pnl.toFixed(2);
    pnlEl.className = 'stat-value ' + (fullStats.net_pnl >= 0 ? 'positive' : 'negative');
}

function getSession(timestamp) {
    const date = new Date(timestamp);
    const utcHour = date.getUTCHours();
    const utcMinute = date.getUTCMinutes();
    const timeInMinutes = utcHour * 60 + utcMinute;
    
    // Full Traditional Trading Sessions (UTC)
    // Asia:   00:00 - 06:00 UTC (0 - 360 minutes)
    // London: 07:00 - 16:00 UTC (420 - 960 minutes)
    // NY:     13:00 - 21:00 UTC (780 - 1260 minutes)
    if (timeInMinutes >= 0 && timeInMinutes < 360) return 'Asia';
    if (timeInMinutes >= 420 && timeInMinutes < 960) return 'London';
    if (timeInMinutes >= 780 && timeInMinutes < 1260) return 'New York';
    return 'Others';
}

function renderCharts() {
    renderPnLBarChart();
    renderWinLossChart();
    renderWinLossCountChart();
    renderSessionChart();
}

function hideLoader(chartId) {
    const loader = document.getElementById(chartId + '-loading');
    if (loader) loader.style.display = 'none';
}

function renderPnLBarChart() {
    const ctx = document.getElementById('pnlBarChart').getContext('2d');
    if (pnlBarChart) pnlBarChart.destroy();
    hideLoader('pnlBarChart');

    const count = Math.min(selectedTradeCount, positionHistory.length);
    const sortedPositions = [...positionHistory].sort((a, b) => a.exit_time - b.exit_time).slice(-count);

    const labels = sortedPositions.map((p, i) => `#${i + 1}`);
    const data = sortedPositions.map(p => p.net_pnl || 0);
    const colors = data.map(v => v >= 0 ? 'rgba(34, 197, 94, 0.9)' : 'rgba(239, 68, 68, 0.9)');

    pnlBarChart = new Chart(ctx, {
        type: 'bar',
        data: {
            labels: labels,
            datasets: [{
                label: 'PnL (USDT)',
                data: data,
                backgroundColor: colors,
                borderColor: colors,
                borderWidth: 0,
                borderRadius: 1,
                barPercentage: 0.9,
                categoryPercentage: 0.95,
            }]
        },
        options: {
            responsive: true,
            maintainAspectRatio: false,
            plugins: {
                legend: { display: false },
                tooltip: {
                    callbacks: {
                        title: (ctx) => {
                            const pos = sortedPositions[ctx[0].dataIndex];
                            return pos?.symbol || '';
                        },
                        label: (ctx) => {
                            const pos = sortedPositions[ctx.dataIndex];
                            const pnl = ctx.raw;
                            return `Net PnL: ${pnl >= 0 ? '+' : ''}${pnl.toFixed(2)} USDT`;
                        },
                        afterLabel: (ctx) => {
                            const pos = sortedPositions[ctx.dataIndex];
                            if (!pos) return '';
                            const lines = [
                                `Side: ${pos.side}`,
                                `Entry: ${pos.entry_price}`,
                                `Duration: ${pos.duration}`,
                            ];
                            if (pos.trade_count > 1) {
                                lines.push(`Closes: ${pos.trade_count} (includes partials)`);
                            }
                            return lines;
                        }
                    }
                }
            },
            scales: {
                x: { display: false, grid: { display: false } },
                y: { display: true, grid: { color: '#374151' }, ticks: { callback: (v) => v.toFixed(1) } }
            }
        }
    });
}

function renderWinLossChart() {
    const ctx = document.getElementById('winLossChart').getContext('2d');
    if (winLossChart) winLossChart.destroy();
    hideLoader('winLossChart');

    const count = Math.min(selectedTradeCount, positionHistory.length);
    const positions = positionHistory.slice(0, count);

    const wins = positions.filter(p => p.result === 'WIN');
    const losses = positions.filter(p => p.result === 'LOSS');

    const totalWinPnL = wins.reduce((sum, p) => sum + (p.net_pnl || 0), 0);
    const totalLossPnL = Math.abs(losses.reduce((sum, p) => sum + (p.net_pnl || 0), 0));

    winLossChart = new Chart(ctx, {
        type: 'pie',
        data: {
            labels: [`Wins (+${totalWinPnL.toFixed(2)})`, `Losses (-${totalLossPnL.toFixed(2)})`],
            datasets: [{
                data: [totalWinPnL, totalLossPnL],
                backgroundColor: ['rgba(34, 197, 94, 0.8)', 'rgba(239, 68, 68, 0.8)'],
                borderColor: ['rgba(34, 197, 94, 1)', 'rgba(239, 68, 68, 1)'],
                borderWidth: 2,
            }]
        },
        options: {
            responsive: true,
            maintainAspectRatio: false,
            plugins: {
                legend: { display: true, position: 'bottom', labels: { padding: 15, usePointStyle: true, pointStyle: 'circle' } },
                tooltip: {
                    callbacks: {
                        label: (ctx) => {
                            const value = ctx.raw.toFixed(2);
                            const total = totalWinPnL + totalLossPnL;
                            const pct = total > 0 ? ((ctx.raw / total) * 100).toFixed(1) : 0;
                            return `${value} USDT (${pct}%)`;
                        }
                    }
                }
            }
        }
    });
}

function renderWinLossCountChart() {
    const ctx = document.getElementById('winLossCountChart').getContext('2d');
    if (winLossCountChart) winLossCountChart.destroy();
    hideLoader('winLossCountChart');

    const count = Math.min(selectedTradeCount, positionHistory.length);
    const positions = positionHistory.slice(0, count);

    const winCount = positions.filter(p => p.result === 'WIN').length;
    const lossCount = positions.filter(p => p.result === 'LOSS').length;
    const total = winCount + lossCount;
    const winRate = total > 0 ? ((winCount / total) * 100).toFixed(1) : 0;

    winLossCountChart = new Chart(ctx, {
        type: 'pie',
        data: {
            labels: [`Wins (${winCount})`, `Losses (${lossCount})`],
            datasets: [{
                data: [winCount, lossCount],
                backgroundColor: ['rgba(34, 197, 94, 0.8)', 'rgba(239, 68, 68, 0.8)'],
                borderColor: ['rgba(34, 197, 94, 1)', 'rgba(239, 68, 68, 1)'],
                borderWidth: 2,
            }]
        },
        options: {
            responsive: true,
            maintainAspectRatio: false,
            plugins: {
                legend: { display: true, position: 'bottom', labels: { padding: 15, usePointStyle: true, pointStyle: 'circle' } },
                tooltip: {
                    callbacks: {
                        label: (ctx) => {
                            const value = ctx.raw;
                            const pct = total > 0 ? ((value / total) * 100).toFixed(1) : 0;
                            return `${value} trades (${pct}%)`;
                        },
                        afterBody: () => `Win Rate: ${winRate}%`
                    }
                }
            }
        }
    });
}

function renderSessionChart() {
    const ctx = document.getElementById('sessionChart').getContext('2d');
    if (sessionChart) sessionChart.destroy();
    hideLoader('sessionChart');

    const count = Math.min(selectedTradeCount, positionHistory.length);
    const positions = positionHistory.slice(0, count);

    const sessions = ['Asia', 'London', 'New York', 'Others'];
    const sessionData = {};
    sessions.forEach(s => { sessionData[s] = { wins: 0, losses: 0, winPnL: 0, lossPnL: 0 }; });

    // Use pre-aggregated positions from backend
    for (const pos of positions) {
        const session = getSession(pos.exit_time * 1000);
        
        if (pos.result === 'WIN') {
            sessionData[session].wins++;
            sessionData[session].winPnL += pos.net_pnl || 0;
        } else {
            sessionData[session].losses++;
            sessionData[session].lossPnL += Math.abs(pos.net_pnl || 0);
        }
    }

    sessionChart = new Chart(ctx, {
        type: 'bar',
        data: {
            labels: sessions,
            datasets: [
                { label: 'Wins (USDT)', data: sessions.map(s => sessionData[s].winPnL), backgroundColor: 'rgba(34, 197, 94, 0.8)', borderColor: 'rgba(34, 197, 94, 1)', borderWidth: 1, borderRadius: 4 },
                { label: 'Losses (USDT)', data: sessions.map(s => sessionData[s].lossPnL), backgroundColor: 'rgba(239, 68, 68, 0.8)', borderColor: 'rgba(239, 68, 68, 1)', borderWidth: 1, borderRadius: 4 }
            ]
        },
        options: {
            responsive: true,
            maintainAspectRatio: false,
            plugins: {
                legend: { display: true, position: 'top', labels: { boxWidth: 12, padding: 15 } },
                tooltip: {
                    callbacks: {
                        afterLabel: (ctx) => {
                            const session = sessions[ctx.dataIndex];
                            const data = sessionData[session];
                            return ctx.datasetIndex === 0 ? `${data.wins} winning trades` : `${data.losses} losing trades`;
                        }
                    }
                }
            },
            scales: {
                x: { display: true, grid: { display: false } },
                y: { display: true, grid: { color: '#374151' }, beginAtZero: true, ticks: { callback: (v) => v.toFixed(1) } }
            }
        }
    });
}

async function loadPositions() {
    const container = document.getElementById('positions-container');
    
    try {
        await loadTicker();
        const res = await fetchWithExchange('/api/chart/positions');
        if (!res.ok) throw new Error('Failed to fetch');
        const allPositions = await res.json();

        const positions = allPositions.filter(p => p.active_pos && p.active_pos !== 0);
        totalUnrealizedPnL = 0;

        if (!positions || positions.length === 0) {
            container.innerHTML = '<div class="empty-state">No open positions</div>';
            updateUnrealizedPnL();
            return;
        }

        let html = `<table class="positions-table"><thead><tr><th>Symbol</th><th>Side</th><th>Size</th><th>Entry</th><th>Current</th><th>PnL</th><th>TP / SL</th><th>Margin</th></tr></thead><tbody>`;

        positions.forEach(pos => {
            const activePos = pos.active_pos || 0;
            const side = activePos > 0 ? 'LONG' : 'SHORT';
            const sideClass = activePos > 0 ? 'side-long' : 'side-short';
            const size = Math.abs(activePos);
            const entryPrice = pos.avg_price || 0;
            const symbol = pairToSymbol(pos.pair);
            const currentPrice = tickerPrices[symbol] || pos.mark_price || 0;
            
            let pnl = 0;
            if (entryPrice > 0 && currentPrice > 0) {
                pnl = activePos > 0 ? (currentPrice - entryPrice) * size : (entryPrice - currentPrice) * size;
            }
            totalUnrealizedPnL += pnl;
            const pnlClass = pnl >= 0 ? 'side-long' : 'side-short';
            const tp = pos.take_profit_trigger || 0;
            const sl = pos.stop_loss_trigger || 0;

            html += `<tr><td><strong>${pos.pair || '--'}</strong></td><td class="${sideClass}">${side}</td><td>${formatQty(size)}</td><td>${formatPrice(entryPrice)}</td><td>${formatPrice(currentPrice)}</td><td class="${pnlClass}">${pnl >= 0 ? '+' : ''}${formatNumber(pnl)}</td><td><span class="side-long">${formatPrice(tp)}</span> / <span class="side-short">${formatPrice(sl)}</span></td><td>${formatNumber(pos.locked_user_margin || pos.locked_margin || 0)}</td></tr>`;
        });

        html += '</tbody></table>';
        container.innerHTML = html;
        updateUnrealizedPnL();
    } catch (err) {
        console.error('Failed to load positions:', err);
        container.innerHTML = '<div class="empty-state">Failed to load positions</div>';
    }
}

function updateUnrealizedPnL() {
    const pnlEl = document.getElementById('unrealized-pnl');
    pnlEl.textContent = (totalUnrealizedPnL >= 0 ? '+' : '') + formatNumber(totalUnrealizedPnL);
    pnlEl.className = 'stat-value ' + (totalUnrealizedPnL >= 0 ? 'positive' : 'negative');
    
    const totalEquity = baseEquity + totalUnrealizedPnL;
    document.getElementById('total-equity').textContent = formatNumber(totalEquity);
}

function formatNumber(num) {
    if (num === null || num === undefined) return '--';
    return parseFloat(num).toFixed(2);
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

document.addEventListener('DOMContentLoaded', async () => {
    await ExchangeManager.init();
    ExchangeManager.renderSelector('exchange-selector-container');
    loadAccountData();
    loadPositions();
    loadTradeHistory();
    setInterval(() => { loadAccountData(); loadPositions(); }, 30000);
});
