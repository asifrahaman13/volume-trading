let chart = null;
let candleSeries = null;
let volumeSeries = null;
let cvdSeries = null;
let liquidationZones = [];
let zoneSeriesList = [];

let showWatchlist = true;
let showSessions = false;
let showFootprint = false;
let showVolumeProfile = false;
let showCVD = false;
let showRealtimeBubbles = false;
let sessionSeriesList = [];
let footprintOverlay = null;
let binanceFootprintData = [];
let cvdData = [];

// Auto-refresh state
let autoRefreshInterval = null;
let lastCandleTime = 0;

// WebSocket for real-time kline updates
let klineWS = null;
let useWebSocketKline = true; // Enable WebSocket-based updates

// Historical data loading state
let isLoadingHistory = false;
let oldestCandleTime = 0;
let allCandles = [];
let hasMoreHistory = true;

function toggleOverlay(type) {
    if (type === 'watchlist') {
        showWatchlist = !showWatchlist;
        document.getElementById('toggle-watchlist').classList.toggle('active', showWatchlist);
    } else if (type === 'sessions') {
        showSessions = !showSessions;
        document.getElementById('toggle-sessions').classList.toggle('active', showSessions);
        document.getElementById('legend-session-asia').style.display = showSessions ? 'flex' : 'none';
        document.getElementById('legend-session-london').style.display = showSessions ? 'flex' : 'none';
        document.getElementById('legend-session-newyork').style.display = showSessions ? 'flex' : 'none';
    } else if (type === 'footprint') {
        showFootprint = !showFootprint;
        const btn = document.getElementById('toggle-footprint');
        if (btn) btn.classList.toggle('active', showFootprint);
        
        if (showFootprint) {
            // Hide the candlestick chart, show footprint
            hideMainChart();
            loadFootprintData();
        } else {
            // Show candlestick chart again
            showMainChart();
            clearFootprintOverlay();
        }
        return; // Don't call loadChart when toggling footprint
    } else if (type === 'volumeprofile') {
        showVolumeProfile = !showVolumeProfile;
        const btn = document.getElementById('toggle-volumeprofile');
        if (btn) btn.classList.toggle('active', showVolumeProfile);
        
        // Show/hide legend items
        const legendPoc = document.getElementById('legend-vp-poc');
        const legendVa = document.getElementById('legend-vp-va');
        const legendOutside = document.getElementById('legend-vp-outside');
        const legendOBBullish = document.getElementById('legend-ob-bullish');
        const legendOBBearish = document.getElementById('legend-ob-bearish');
        if (legendPoc) legendPoc.style.display = showVolumeProfile ? 'flex' : 'none';
        if (legendVa) legendVa.style.display = showVolumeProfile ? 'flex' : 'none';
        if (legendOutside) legendOutside.style.display = showVolumeProfile ? 'flex' : 'none';
        if (legendOBBullish) legendOBBullish.style.display = showVolumeProfile ? 'flex' : 'none';
        if (legendOBBearish) legendOBBearish.style.display = showVolumeProfile ? 'flex' : 'none';
        
        // Remove overlay if toggled off
        if (!showVolumeProfile) {
            removeVolumeProfileOverlays();
        }
    } else if (type === 'cvd') {
        showCVD = !showCVD;
        const btn = document.getElementById('toggle-cvd');
        if (btn) btn.classList.toggle('active', showCVD);
        
        // Show/hide CVD legend
        const legendCVD = document.getElementById('legend-cvd');
        if (legendCVD) legendCVD.style.display = showCVD ? 'flex' : 'none';
        
        if (showCVD) {
            loadCVDData();
        } else {
            clearCVDSeries();
        }
        return; // Don't reload chart
    } else if (type === 'realtime-bubbles') {
        showRealtimeBubbles = !showRealtimeBubbles;
        const btn = document.getElementById('toggle-realtime-bubbles');
        if (btn) btn.classList.toggle('active', showRealtimeBubbles);
        
        if (showRealtimeBubbles) {
            // Start real-time footprint bubbles
            if (typeof startRealtimeFootprint === 'function') {
                startRealtimeFootprint();
            }
        } else {
            // Stop real-time footprint bubbles
            if (typeof stopRealtimeFootprint === 'function') {
                stopRealtimeFootprint();
            }
        }
        return; // Don't reload chart
    }
    loadChart();
}

// Full Traditional Trading Sessions in IST (India Standard Time = UTC+5:30)
// Asia:     5:30 AM - 11:30 AM IST (00:00 - 06:00 UTC) - 6 hours
// London:  13:00 PM - 21:00 PM IST (07:00 - 16:00 UTC) - 9 hours
// New York: 19:00 PM - 01:30 AM IST (13:00 - 21:00 UTC) - 8 hours (overlaps with London)
function drawTradingSessions(candles, firstTime, lastTime) {
    // Session times in UTC hours
    const sessions = [
        { name: 'Asia', startHour: 0, endHour: 6, color: 'rgba(147, 197, 253, 0.2)', borderColor: 'rgba(147, 197, 253, 0.6)' },
        { name: 'London', startHour: 7, endHour: 16, color: 'rgba(253, 224, 71, 0.2)', borderColor: 'rgba(253, 224, 71, 0.6)' },
        { name: 'NY', startHour: 13, endHour: 21, color: 'rgba(134, 239, 172, 0.2)', borderColor: 'rgba(134, 239, 172, 0.6)' }
    ];
    
    // Build a map of candle timestamps for quick lookup
    const candleMap = new Map();
    candles.forEach(c => candleMap.set(c.time, c));
    
    // Group candles by day and session
    const sessionBoxes = [];
    
    // Iterate through each day in the data range
    const startDate = new Date(firstTime * 1000);
    const endDate = new Date(lastTime * 1000);
    
    // Start from the beginning of the first day
    let currentDate = new Date(Date.UTC(startDate.getUTCFullYear(), startDate.getUTCMonth(), startDate.getUTCDate()));
    
    while (currentDate <= endDate) {
        sessions.forEach(session => {
            const sessionStart = new Date(currentDate);
            sessionStart.setUTCHours(session.startHour, 0, 0, 0);
            
            const sessionEnd = new Date(currentDate);
            sessionEnd.setUTCHours(session.endHour, 0, 0, 0);
            
            const startTs = Math.floor(sessionStart.getTime() / 1000);
            const endTs = Math.floor(sessionEnd.getTime() / 1000);
            
            // Only process if session overlaps with our data range
            if (endTs >= firstTime && startTs <= lastTime) {
                // Find candles within this session
                const sessionCandles = candles.filter(c => c.time >= startTs && c.time < endTs);
                
                if (sessionCandles.length > 0) {
                    // Calculate actual high/low for this session
                    let sessionHigh = -Infinity;
                    let sessionLow = Infinity;
                    
                    sessionCandles.forEach(c => {
                        if (c.high > sessionHigh) sessionHigh = c.high;
                        if (c.low < sessionLow) sessionLow = c.low;
                    });
                    
                    // Get actual start and end times from candles
                    const actualStart = sessionCandles[0].time;
                    const actualEnd = sessionCandles[sessionCandles.length - 1].time;
                    
                    sessionBoxes.push({
                        name: session.name,
                        startTime: actualStart,
                        endTime: actualEnd,
                        high: sessionHigh,
                        low: sessionLow,
                        color: session.color,
                        borderColor: session.borderColor
                    });
                }
            }
        });
        
        // Move to next day
        currentDate.setUTCDate(currentDate.getUTCDate() + 1);
    }
    
    // Draw each session box using baseline series
    sessionBoxes.forEach(box => {
        // Create a baseline series for the session box (fills from low to high)
        const sessionSeries = chart.addBaselineSeries({
            baseValue: { type: 'price', price: box.low },
            topLineColor: box.borderColor,
            topFillColor1: box.color,
            topFillColor2: box.color,
            bottomLineColor: box.borderColor,
            bottomFillColor1: box.color,
            bottomFillColor2: box.color,
            lineWidth: 1,
            priceLineVisible: false,
            lastValueVisible: false,
        });
        
        // Create data points for the session box top line
        const sessionData = [
            { time: box.startTime, value: box.high },
            { time: box.endTime, value: box.high }
        ];
        
        sessionSeries.setData(sessionData);
        sessionSeriesList.push(sessionSeries);
    });
}

function formatPrice(price) {
    if (!price) return '--';
    if (price < 0.01) return price.toFixed(6);
    if (price < 1) return price.toFixed(4);
    if (price < 100) return price.toFixed(3);
    return price.toFixed(2);
}

function updateInfoPanel(watchData, symbol) {
    const panel = document.getElementById('chart-info-panel');
    
    // Show panel if we have watchlist data with VP info
    const hasWatchData = watchData && watchData.symbol;
    
    if (!hasWatchData) { 
        panel.style.display = 'none'; 
        return; 
    }
    panel.style.display = 'block';
    
    document.getElementById('info-symbol').textContent = symbol;
    
    // VP Level info
    const vpLevel = document.getElementById('info-vp-level');
    if (vpLevel) {
        vpLevel.textContent = watchData.vp_level_type || '--';
    }
    
    // Price context (above/inside/below VA)
    const priceContext = document.getElementById('info-price-context');
    if (priceContext) {
        priceContext.textContent = watchData.price_relative_to_va || '--';
    }
    
    // Algorithm badge for orderflow signals
    const algoBadge = document.getElementById('info-algorithm');
    if (watchData.orderflow && watchData.orderflow.signals && watchData.orderflow.signals.length > 0) {
        algoBadge.style.display = 'inline-block';
        algoBadge.textContent = watchData.orderflow.signals[0];
        algoBadge.className = 'info-badge';
    } else {
        algoBadge.style.display = 'none';
    }
}

function initChart() {
    const container = document.getElementById('chart');
    chart = LightweightCharts.createChart(container, {
        layout: { background: { type: 'solid', color: '#0a0a0a' }, textColor: '#a1a1a1', fontFamily: 'Inter, sans-serif' },
        grid: { vertLines: { color: '#1a1a1a' }, horzLines: { color: '#1a1a1a' } },
        crosshair: { mode: LightweightCharts.CrosshairMode.Normal, vertLine: { color: '#525252', labelBackgroundColor: '#262626' }, horzLine: { color: '#525252', labelBackgroundColor: '#262626' } },
        rightPriceScale: { borderColor: '#262626', scaleMargins: { top: 0.1, bottom: 0.2 } },
        timeScale: { borderColor: '#262626', timeVisible: true, secondsVisible: false },
        localization: { timeFormatter: (timestamp) => {
            const date = new Date(timestamp * 1000);
            const istOffset = 5.5 * 60 * 60 * 1000;
            const istDate = new Date(date.getTime() + istOffset);
            const hours = istDate.getUTCHours().toString().padStart(2, '0');
            const minutes = istDate.getUTCMinutes().toString().padStart(2, '0');
            const day = istDate.getUTCDate();
            const months = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
            const month = months[istDate.getUTCMonth()];
            return `${day} ${month} ${hours}:${minutes}`;
        }},
    });

    candleSeries = chart.addCandlestickSeries({
        upColor: '#22c55e', downColor: '#ef4444', borderDownColor: '#ef4444', borderUpColor: '#22c55e', wickDownColor: '#ef4444', wickUpColor: '#22c55e',
    });

    // Add volume histogram series at the bottom
    volumeSeries = chart.addHistogramSeries({
        priceFormat: { type: 'volume' },
        priceScaleId: 'volume',
    });
    
    // Configure volume scale to be at the bottom (20% of chart height)
    chart.priceScale('volume').applyOptions({
        scaleMargins: { top: 0.85, bottom: 0 },
        borderVisible: false,
    });

    // Add CVD line series (overlaid on volume area)
    cvdSeries = chart.addLineSeries({
        color: '#f59e0b',
        lineWidth: 2,
        priceScaleId: 'cvd',
        lastValueVisible: true,
        priceLineVisible: false,
    });
    
    // Configure CVD scale to share the volume area
    chart.priceScale('cvd').applyOptions({
        scaleMargins: { top: 0.85, bottom: 0 },
        borderVisible: false,
        visible: false,
    });

    window.addEventListener('resize', () => { chart.applyOptions({ width: container.clientWidth, height: container.clientHeight }); });

    chart.subscribeCrosshairMove((param) => {
        const priceInfo = document.getElementById('price-info');
        if (param.time) {
            const data = param.seriesData.get(candleSeries);
            const volData = param.seriesData.get(volumeSeries);
            const cvdDataPoint = param.seriesData.get(cvdSeries);
            if (data) {
                const prec = window.currentPrecision || 2;
                const fp = (p) => p.toFixed(prec);
                const fv = (v) => {
                    if (v >= 1e9) return (v / 1e9).toFixed(2) + 'B';
                    if (v >= 1e6) return (v / 1e6).toFixed(2) + 'M';
                    if (v >= 1e3) return (v / 1e3).toFixed(2) + 'K';
                    return v.toFixed(2);
                };
                let html = `<span><span class="label">O</span> ${fp(data.open)}</span><span><span class="label">H</span> ${fp(data.high)}</span><span><span class="label">L</span> ${fp(data.low)}</span><span><span class="label">C</span> ${fp(data.close)}</span>`;
                if (volData && volData.value) {
                    html += `<span><span class="label">V</span> ${fv(volData.value)}</span>`;
                }
                if (showCVD && cvdDataPoint && cvdDataPoint.value !== undefined) {
                    const cvdColor = cvdDataPoint.value >= 0 ? '#22c55e' : '#ef4444';
                    html += `<span style="color: ${cvdColor};"><span class="label">CVD</span> ${fv(cvdDataPoint.value)}</span>`;
                }
                priceInfo.innerHTML = html;
            }
        } else { priceInfo.innerHTML = ''; }
    });

    // Subscribe to visible range changes to load more history when scrolling back
    chart.timeScale().subscribeVisibleLogicalRangeChange(async (logicalRange) => {
        if (!logicalRange || isLoadingHistory || !hasMoreHistory) return;
        
        // logicalRange.from can be negative when scrolled past the first candle
        // Load more when the visible range includes or is near the first candle
        if (logicalRange.from < 50) {
            console.log('Triggering history load, logicalRange:', logicalRange);
            await loadMoreHistory();
        }
    });
}

async function loadSymbols() {
    try {
        const res = await fetchWithExchange('/api/config/symbols');
        const symbols = await res.json();
        document.getElementById('symbol').innerHTML = symbols.map(s => `<option value="${s}">${s}</option>`).join('');
    } catch (err) { console.error('Failed to load symbols:', err); }
}

async function loadChartConfig() {
    try {
        const res = await fetchWithExchange('/api/config/chart');
        const config = await res.json();
        
        // Candle count is now fixed at 1000 (infinite scrolling handles history)
        window.defaultCandleCount = 1000;
        
        const timeframeSelect = document.getElementById('timeframe');
        const timeframeOptions = config.chart.timeframe_options || ['1m', '5m', '15m', '1h', '4h', '1d'];
        const defaultTimeframe = config.chart.default_timeframe || '15m';
        timeframeSelect.innerHTML = timeframeOptions.map(tf => `<option value="${tf}" ${tf === defaultTimeframe ? 'selected' : ''}>${tf.toUpperCase()}</option>`).join('');
        
        window.chartConfig = config;
        return config;
    } catch (err) { console.error('Failed to load chart config:', err); return null; }
}

// Load more historical candles when scrolling back
async function loadMoreHistory() {
    if (isLoadingHistory || !hasMoreHistory || oldestCandleTime === 0) {
        console.log('loadMoreHistory skipped:', { isLoadingHistory, hasMoreHistory, oldestCandleTime });
        return;
    }
    
    isLoadingHistory = true;
    const statusMsg = document.getElementById('status-message');
    const originalStatus = statusMsg.textContent;
    statusMsg.textContent = 'Loading more history...';
    
    try {
        const symbol = document.getElementById('symbol').value.toUpperCase();
        const timeframe = document.getElementById('timeframe').value;
        const batchSize = 500; // Load 500 candles at a time
        
        // Fetch candles before the oldest one we have
        const endTime = oldestCandleTime - 1;
        console.log('Fetching history before:', new Date(endTime * 1000), 'endTime:', endTime);
        const res = await fetchWithExchange(`/api/chart/candles?symbol=${symbol}&timeframe=${timeframe}&limit=${batchSize}&end_time=${endTime}`);
        
        if (!res.ok) {
            console.log('API response not ok:', res.status);
            hasMoreHistory = false;
            return;
        }
        
        const newCandles = await res.json();
        console.log('Received candles:', newCandles?.length || 0);
        
        if (!newCandles || newCandles.length === 0) {
            hasMoreHistory = false;
            statusMsg.textContent = originalStatus + ' (no more history)';
            return;
        }
        
        // Filter out any duplicates and merge
        const existingTimes = new Set(allCandles.map(c => c.time));
        const uniqueNewCandles = newCandles.filter(c => !existingTimes.has(c.time));
        console.log('Unique new candles:', uniqueNewCandles.length);
        
        if (uniqueNewCandles.length === 0) {
            hasMoreHistory = false;
            return;
        }
        
        // Prepend new candles to our array
        allCandles = [...uniqueNewCandles, ...allCandles];
        oldestCandleTime = allCandles[0].time;
        console.log('Total candles now:', allCandles.length, 'oldest:', new Date(oldestCandleTime * 1000));
        
        // Update the chart with all candles
        candleSeries.setData(allCandles);
        
        // Update volume data
        const volumeData = allCandles.map(c => ({
            time: c.time,
            value: c.volume,
            color: c.close >= c.open ? 'rgba(34, 197, 94, 0.5)' : 'rgba(239, 68, 68, 0.5)'
        }));
        volumeSeries.setData(volumeData);
        
        // Update sessions if enabled
        if (showSessions) {
            sessionSeriesList.forEach(s => chart.removeSeries(s));
            sessionSeriesList = [];
            const firstTime = allCandles[0].time;
            const lastTime = allCandles[allCandles.length - 1].time;
            drawTradingSessions(allCandles, firstTime, lastTime);
        }
        
        statusMsg.textContent = `${allCandles.length} candles loaded`;
        
        // If we got fewer candles than requested, we've reached the end
        if (newCandles.length < batchSize) {
            hasMoreHistory = false;
        }
    } catch (err) {
        console.error('Failed to load history:', err);
        statusMsg.textContent = originalStatus;
    } finally {
        isLoadingHistory = false;
    }
}

async function loadChart() {
    const symbol = document.getElementById('symbol').value.toUpperCase();
    const timeframe = document.getElementById('timeframe').value;
    const candleCount = window.defaultCandleCount || 1000;
    const loading = document.getElementById('loading');
    const statusMsg = document.getElementById('status-message');

    loading.classList.add('visible');
    statusMsg.textContent = `Loading ${symbol} ${timeframe}...`;

    // Reset history state for new chart load
    allCandles = [];
    oldestCandleTime = 0;
    hasMoreHistory = true;
    isLoadingHistory = false;

    try {
        const [candleRes, precisionRes] = await Promise.all([
            fetchWithExchange(`/api/chart/candles?symbol=${symbol}&timeframe=${timeframe}&limit=${candleCount}`),
            fetchWithExchange(`/api/market/precision?symbol=${symbol}`)
        ]);
        
        if (!candleRes.ok) throw new Error('Failed to fetch candles');
        const candles = await candleRes.json();

        // Store candles for history tracking
        allCandles = [...candles];
        oldestCandleTime = candles.length > 0 ? candles[0].time : 0;

        let precision = 2;
        if (precisionRes.ok) { const pd = await precisionRes.json(); precision = pd.precision || 2; }

        candleSeries.applyOptions({ priceFormat: { type: 'price', precision: precision, minMove: Math.pow(10, -precision) } });
        window.currentPrecision = precision;

        liquidationZones.forEach(zone => { if (zone.priceLine) candleSeries.removePriceLine(zone.priceLine); });
        liquidationZones = [];
        zoneSeriesList.forEach(s => chart.removeSeries(s));
        zoneSeriesList = [];
        sessionSeriesList.forEach(s => chart.removeSeries(s));
        sessionSeriesList = [];
        
        // Clear VP overlays when loading new chart
        removeVolumeProfileOverlays();

        candleSeries.setData(candles);
        
        // Set volume data with colors based on candle direction
        const volumeData = candles.map(c => ({
            time: c.time,
            value: c.volume,
            color: c.close >= c.open ? 'rgba(34, 197, 94, 0.5)' : 'rgba(239, 68, 68, 0.5)'
        }));
        volumeSeries.setData(volumeData);
        
        lastCandleTime = candles.length > 0 ? candles[candles.length - 1].time : 0;
        
        const firstTime = candles.length > 0 ? candles[0].time : 0;
        const lastTime = candles.length > 0 ? candles[candles.length - 1].time : 0;

        // Draw trading sessions if enabled
        if (showSessions && candles.length > 0) {
            drawTradingSessions(candles, firstTime, lastTime);
        }

        
        // Fetch watchlist data for info panel
        const watchRes = await fetchWithExchange(`/api/chart/watchlist?symbol=${symbol}`);
        const watchData = watchRes.ok ? await watchRes.json() : {};
        updateInfoPanel(watchData, symbol);
        
        // Structure-based Volume Profile rendering (consolidation → impulsive move)
        let structureVPCount = 0;
        if (showVolumeProfile) {
            try {
                // Load structure-based VPs (Order Blocks with VP)
                await loadStructureVP();
                structureVPCount = currentStructureVPs.length;
            } catch (vpErr) {
                console.warn('Failed to load Structure VPs:', vpErr);
            }
        } else {
            // Remove VP overlays if toggled off
            removeVolumeProfileOverlays();
        }

        let statusParts = [`${symbol}`, `${candles.length} candles`];
        if (showVolumeProfile && structureVPCount > 0) {
            statusParts.push(`VP: ${structureVPCount} OB zones`);
        }
        if (showSessions) {
            statusParts.push('Sessions');
        }
        statusMsg.textContent = statusParts.join(' · ');

        chart.timeScale().fitContent();
        loading.classList.remove('visible');
    } catch (err) {
        loading.classList.remove('visible');
        statusMsg.textContent = `Error: ${err.message}`;
        console.error(err);
    }
}

function getUrlSymbol() {
    return new URLSearchParams(window.location.search).get('symbol');
}

document.getElementById('symbol').addEventListener('change', () => { loadChart(); restartAutoRefresh(); });
document.getElementById('timeframe').addEventListener('change', () => { loadChart(); restartAutoRefresh(); });

// Connect to kline WebSocket for real-time updates
function connectKlineWS() {
    if (klineWS) {
        klineWS.close();
        klineWS = null;
    }
    
    if (!useWebSocketKline) return;
    
    const symbol = document.getElementById('symbol').value.toUpperCase();
    const timeframe = document.getElementById('timeframe').value;
    
    const wsProtocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const wsUrl = `${wsProtocol}//${window.location.host}/ws/kline?symbol=${symbol}&timeframe=${timeframe}`;
    
    console.log('Connecting to kline WebSocket:', wsUrl);
    
    klineWS = new WebSocket(wsUrl);
    
    klineWS.onopen = () => {
        console.log('✅ Kline WebSocket connected for', symbol, timeframe);
        // Update status
        const statusDot = document.getElementById('connection-status');
        const statusText = document.getElementById('status-text');
        if (statusDot) statusDot.style.background = '#22c55e';
        if (statusText) statusText.textContent = 'Live';
    };
    
    klineWS.onmessage = (event) => {
        try {
            const data = JSON.parse(event.data);
            if (data.type === 'kline' && data.kline) {
                handleKlineUpdate(data.kline);
            }
        } catch (err) {
            console.error('Failed to parse kline message:', err);
        }
    };
    
    klineWS.onclose = () => {
        console.log('Kline WebSocket closed');
        const statusDot = document.getElementById('connection-status');
        const statusText = document.getElementById('status-text');
        if (statusDot) statusDot.style.background = '#f59e0b';
        if (statusText) statusText.textContent = 'Reconnecting...';
        
        // Reconnect after delay
        setTimeout(() => {
            if (useWebSocketKline) {
                connectKlineWS();
            }
        }, 3000);
    };
    
    klineWS.onerror = (err) => {
        console.error('Kline WebSocket error:', err);
    };
}

// Disconnect kline WebSocket
function disconnectKlineWS() {
    if (klineWS) {
        klineWS.close();
        klineWS = null;
    }
}

// Handle real-time kline update from WebSocket
function handleKlineUpdate(kline) {
    if (!candleSeries || !volumeSeries) return;
    
    const candle = {
        time: kline.time,
        open: kline.open,
        high: kline.high,
        low: kline.low,
        close: kline.close,
        volume: kline.volume
    };
    
    // Check if this is an update to existing candle or a new candle
    if (candle.time === lastCandleTime) {
        // Update existing candle
        candleSeries.update(candle);
        volumeSeries.update({
            time: candle.time,
            value: candle.volume,
            color: candle.close >= candle.open ? 'rgba(34, 197, 94, 0.5)' : 'rgba(239, 68, 68, 0.5)'
        });
        
        // Update in allCandles
        if (allCandles.length > 0) {
            allCandles[allCandles.length - 1] = candle;
        }
    } else if (candle.time > lastCandleTime) {
        // New candle
        lastCandleTime = candle.time;
        
        // Add to allCandles
        allCandles.push(candle);
        
        // Update chart
        candleSeries.update(candle);
        volumeSeries.update({
            time: candle.time,
            value: candle.volume,
            color: candle.close >= candle.open ? 'rgba(34, 197, 94, 0.5)' : 'rgba(239, 68, 68, 0.5)'
        });
        
        console.log('New candle:', new Date(candle.time * 1000).toLocaleTimeString(), 'close:', candle.close);
    }
    
    // Update price info
    updatePriceInfo(candle);
}

// Update price info display
function updatePriceInfo(candle) {
    const priceInfo = document.getElementById('price-info');
    if (priceInfo && candle) {
        const change = candle.close - candle.open;
        const changePercent = (change / candle.open * 100).toFixed(2);
        const color = change >= 0 ? '#22c55e' : '#ef4444';
        priceInfo.innerHTML = `<span style="color:${color}">${candle.close.toFixed(2)} (${change >= 0 ? '+' : ''}${changePercent}%)</span>`;
    }
}

// Start auto-refresh (now uses WebSocket primarily)
function startAutoRefresh() {
    stopAutoRefresh();
    
    if (useWebSocketKline) {
        // Use WebSocket for real-time updates
        connectKlineWS();
    } else {
        // Fallback to REST polling
        autoRefreshInterval = setInterval(updateCandles, 2000);
    }
}

// Stop auto-refresh
function stopAutoRefresh() {
    if (autoRefreshInterval) {
        clearInterval(autoRefreshInterval);
        autoRefreshInterval = null;
    }
    disconnectKlineWS();
}

// Restart auto-refresh (when symbol/timeframe changes)
function restartAutoRefresh() {
    stopAutoRefresh();
    startAutoRefresh();
}

// Update only candles (lightweight update without full reload)
async function updateCandles() {
    const symbol = document.getElementById('symbol').value.toUpperCase();
    const timeframe = document.getElementById('timeframe').value;
    const candleCount = window.defaultCandleCount || 1000;
    
    try {
        const candleRes = await fetchWithExchange(`/api/chart/candles?symbol=${symbol}&timeframe=${timeframe}&limit=${candleCount}`);
        if (!candleRes.ok) return;
        
        const candles = await candleRes.json();
        if (!candles || candles.length === 0) return;
        
        const latestCandle = candles[candles.length - 1];
        
        // Check if we have new data
        if (latestCandle.time === lastCandleTime) {
            // Same candle, just update it (price might have changed)
            candleSeries.update(latestCandle);
            // Update volume for current candle
            volumeSeries.update({
                time: latestCandle.time,
                value: latestCandle.volume,
                color: latestCandle.close >= latestCandle.open ? 'rgba(34, 197, 94, 0.5)' : 'rgba(239, 68, 68, 0.5)'
            });
            // Update the last candle in allCandles too
            if (allCandles.length > 0) {
                allCandles[allCandles.length - 1] = latestCandle;
            }
        } else {
            // New candle - append to allCandles and update chart
            if (allCandles.length > 0) {
                // Find new candles that aren't in allCandles
                const existingTimes = new Set(allCandles.map(c => c.time));
                const newCandles = candles.filter(c => !existingTimes.has(c.time));
                if (newCandles.length > 0) {
                    allCandles = [...allCandles, ...newCandles];
                }
            }
            candleSeries.setData(allCandles.length > 0 ? allCandles : candles);
            // Update volume data
            const volumeSource = allCandles.length > 0 ? allCandles : candles;
            const volumeData = volumeSource.map(c => ({
                time: c.time,
                value: c.volume,
                color: c.close >= c.open ? 'rgba(34, 197, 94, 0.5)' : 'rgba(239, 68, 68, 0.5)'
            }));
            volumeSeries.setData(volumeData);
            lastCandleTime = latestCandle.time;
        }
    } catch (err) {
        console.error('Auto-refresh error:', err);
    }
}

document.addEventListener('DOMContentLoaded', async () => {
    await ExchangeManager.init();
    ExchangeManager.renderSelector('exchange-selector-container');
    initChart();
    await loadChartConfig();
    await loadSymbols();
    const urlSymbol = getUrlSymbol();
    if (urlSymbol) {
        const select = document.getElementById('symbol');
        const upperSymbol = urlSymbol.toUpperCase();
        const option = Array.from(select.options).find(o => o.value.toUpperCase() === upperSymbol);
        if (option) {
            select.value = option.value;
        } else {
            console.warn('URL symbol not found in options:', urlSymbol);
        }
    }
    loadChart();
    startAutoRefresh();
});

// ============================================================================
// BINANCE FOOTPRINT CHART (Real Orderflow from aggTrade)
// ============================================================================

let footprintChart = null;
let footprintCandleSeries = null;
let footprintVolumeSeries = null;

function hideMainChart() {
    const chartDiv = document.getElementById('chart');
    if (chartDiv) {
        chartDiv.style.visibility = 'hidden';
    }
}

function showMainChart() {
    const chartDiv = document.getElementById('chart');
    if (chartDiv) {
        chartDiv.style.visibility = 'visible';
    }
    // Destroy footprint chart
    if (footprintChart) {
        footprintChart.remove();
        footprintChart = null;
        footprintCandleSeries = null;
        footprintVolumeSeries = null;
    }
    if (footprintOverlay) {
        footprintOverlay.remove();
        footprintOverlay = null;
    }
    // Remove footprint container
    const fpContainer = document.getElementById('footprint-container');
    if (fpContainer) {
        fpContainer.remove();
    }
}

// CVD (Cumulative Volume Delta) functions
async function loadCVDData() {
    if (!chart || !cvdSeries) return;
    
    const symbol = document.getElementById('symbol').value.toUpperCase();
    const timeframe = document.getElementById('timeframe').value;
    const limit = allCandles.length > 0 ? allCandles.length : 300;
    
    try {
        const res = await fetch(`/api/chart/cvd?symbol=${symbol}&timeframe=${timeframe}&limit=${limit}`);
        if (!res.ok) {
            console.error('Failed to load CVD data');
            return;
        }
        cvdData = await res.json();
        
        // Format data for the line series
        const lineData = cvdData.map(d => ({
            time: d.time,
            value: d.cvd
        }));
        
        // Log CVD range for debugging
        if (lineData.length > 0) {
            const firstTime = new Date(lineData[0].time * 1000);
            const lastTime = new Date(lineData[lineData.length - 1].time * 1000);
            console.log(`📊 CVD: ${lineData.length} points from ${firstTime.toLocaleString()} to ${lastTime.toLocaleString()}`);
        }
        
        cvdSeries.setData(lineData);
        
        // Make CVD scale visible when data is loaded
        chart.priceScale('cvd').applyOptions({
            visible: true,
        });
        
    } catch (err) {
        console.error('Error loading CVD data:', err);
    }
}

function clearCVDSeries() {
    if (cvdSeries) {
        cvdSeries.setData([]);
        cvdData = [];
        if (chart) {
            chart.priceScale('cvd').applyOptions({
                visible: false,
            });
        }
    }
}

let footprintOldestTimestamp = null;
let isLoadingMoreFootprint = false;

async function loadFootprintData(endTime = null) {
    const symbol = document.getElementById('symbol').value.toUpperCase();
    const timeframe = document.getElementById('timeframe').value;
    
    try {
        let url = `/api/chart/binance-footprint?symbol=${symbol}&timeframe=${timeframe}&limit=100`;
        if (endTime) {
            url += `&endTime=${endTime}`;
        }
        
        const res = await fetch(url);
        if (!res.ok) {
            console.error('Failed to load Binance footprint data');
            return;
        }
        const newData = await res.json();
        console.log('Loaded Binance footprint data:', newData.length, 'candles, timeframe:', timeframe);
        
        if (endTime && binanceFootprintData.length > 0) {
            // Prepend older data (avoid duplicates)
            const existingTimestamps = new Set(binanceFootprintData.map(c => c.timestamp));
            const uniqueNewData = newData.filter(c => !existingTimestamps.has(c.timestamp));
            binanceFootprintData = [...uniqueNewData, ...binanceFootprintData];
        } else {
            binanceFootprintData = newData;
        }
        
        // Track oldest timestamp for pagination
        if (binanceFootprintData.length > 0) {
            footprintOldestTimestamp = binanceFootprintData[0].timestamp * 1000; // Convert to ms
        }
        
        if (!endTime) {
            createFootprintChart();
        } else {
            updateFootprintChartData();
        }
    } catch (err) {
        console.error('Error loading footprint data:', err);
    }
}

async function loadMoreFootprintHistory() {
    if (isLoadingMoreFootprint || !footprintOldestTimestamp) return;
    
    isLoadingMoreFootprint = true;
    console.log('Loading more footprint history before:', new Date(footprintOldestTimestamp));
    
    await loadFootprintData(footprintOldestTimestamp);
    
    isLoadingMoreFootprint = false;
}

function updateFootprintChartData() {
    if (!footprintChart || !footprintCandleSeries || !binanceFootprintData.length) return;
    
    // Update candle data
    const candleData = binanceFootprintData
        .map(c => ({
            time: c.timestamp,
            open: c.open,
            high: c.high,
            low: c.low,
            close: c.close,
        }))
        .sort((a, b) => a.time - b.time);
    
    // Update delta data
    const deltaData = binanceFootprintData
        .map(c => ({
            time: c.timestamp,
            value: Math.abs(c.delta || 0),
            color: (c.delta || 0) >= 0 ? 'rgba(34, 197, 94, 0.8)' : 'rgba(239, 68, 68, 0.8)',
        }))
        .sort((a, b) => a.time - b.time);
    
    footprintCandleSeries.setData(candleData);
    footprintVolumeSeries.setData(deltaData);
    renderFootprintOverlay();
}

function clearFootprintOverlay() {
    if (footprintChart) {
        footprintChart.remove();
        footprintChart = null;
        footprintCandleSeries = null;
        footprintVolumeSeries = null;
    }
    if (footprintOverlay) {
        footprintOverlay.remove();
        footprintOverlay = null;
    }
    binanceFootprintData = [];
}

function createFootprintChart() {
    if (!binanceFootprintData.length) {
        console.log('No footprint data to display');
        return;
    }
    
    const container = document.getElementById('chart').parentElement;
    
    // Remove existing footprint elements
    const existingFp = document.getElementById('footprint-container');
    if (existingFp) existingFp.remove();
    
    if (footprintChart) {
        footprintChart.remove();
        footprintChart = null;
    }
    if (footprintOverlay) {
        footprintOverlay.remove();
        footprintOverlay = null;
    }
    
    // Create footprint chart container (dark theme)
    const fpContainer = document.createElement('div');
    fpContainer.id = 'footprint-container';
    fpContainer.style.cssText = 'position:absolute;top:0;left:0;width:100%;height:100%;z-index:50;background:#0a0a0a;';
    container.appendChild(fpContainer);
    
    console.log('Creating footprint chart with', binanceFootprintData.length, 'candles');
    
    // Create LightweightCharts instance - dark theme matching main chart
    footprintChart = LightweightCharts.createChart(fpContainer, {
        width: fpContainer.clientWidth,
        height: fpContainer.clientHeight,
        layout: {
            background: { type: 'solid', color: '#0a0a0a' },
            textColor: '#a1a1a1',
            fontFamily: 'Inter, sans-serif',
        },
        grid: {
            vertLines: { color: '#1a1a1a' },
            horzLines: { color: '#1a1a1a' },
        },
        crosshair: {
            mode: LightweightCharts.CrosshairMode.Normal,
            vertLine: { color: '#525252', width: 1, style: 0, labelBackgroundColor: '#262626' },
            horzLine: { color: '#525252', width: 1, style: 0, labelBackgroundColor: '#262626' },
        },
        rightPriceScale: {
            borderColor: '#262626',
            scaleMargins: { top: 0.05, bottom: 0.15 },
            autoScale: true,
        },
        timeScale: {
            borderColor: '#262626',
            timeVisible: true,
            secondsVisible: false,
            rightOffset: 5,
            barSpacing: 14,
            minBarSpacing: 10,
        },
        localization: {
            priceFormatter: (price) => {
                if (price >= 10000) return price.toFixed(1);
                if (price >= 100) return price.toFixed(2);
                if (price >= 1) return price.toFixed(3);
                return price.toFixed(5);
            },
            timeFormatter: (timestamp) => {
                const date = new Date(timestamp * 1000);
                return date.toLocaleTimeString('en-IN', { hour: '2-digit', minute: '2-digit', hour12: false });
            },
        },
    });
    
    // Add candlestick series - hollow style for footprint
    footprintCandleSeries = footprintChart.addCandlestickSeries({
        upColor: 'rgba(255, 255, 255, 0)',
        downColor: 'rgba(255, 255, 255, 0)',
        borderUpColor: '#22c55e',
        borderDownColor: '#ef4444',
        wickUpColor: '#22c55e',
        wickDownColor: '#ef4444',
        priceFormat: {
            type: 'price',
            precision: 4,
            minMove: 0.0001,
        },
    });
    
    // Add delta volume series at bottom
    footprintVolumeSeries = footprintChart.addHistogramSeries({
        priceFormat: { type: 'volume' },
        priceScaleId: 'delta',
    });
    
    footprintChart.priceScale('delta').applyOptions({
        scaleMargins: { top: 0.85, bottom: 0 },
        borderVisible: false,
    });
    
    // Prepare candle data - sort by time
    const candleData = binanceFootprintData
        .map(c => ({
            time: c.timestamp,
            open: c.open,
            high: c.high,
            low: c.low,
            close: c.close,
        }))
        .sort((a, b) => a.time - b.time);
    
    // Prepare delta data
    const deltaData = binanceFootprintData
        .map(c => ({
            time: c.timestamp,
            value: Math.abs(c.delta || 0),
            color: (c.delta || 0) >= 0 ? 'rgba(34, 197, 94, 0.8)' : 'rgba(239, 68, 68, 0.8)',
        }))
        .sort((a, b) => a.time - b.time);
    
    footprintCandleSeries.setData(candleData);
    footprintVolumeSeries.setData(deltaData);
    
    // Set price precision based on price magnitude
    if (candleData.length > 0) {
        const avgPrice = candleData.reduce((sum, c) => sum + c.close, 0) / candleData.length;
        let precision = 2, minMove = 0.01;
        if (avgPrice < 1) { precision = 5; minMove = 0.00001; }
        else if (avgPrice < 10) { precision = 4; minMove = 0.0001; }
        else if (avgPrice < 100) { precision = 3; minMove = 0.001; }
        else if (avgPrice < 1000) { precision = 2; minMove = 0.01; }
        else { precision = 1; minMove = 0.1; }
        
        footprintCandleSeries.applyOptions({
            priceFormat: { type: 'price', precision, minMove },
        });
    }
    
    // Create canvas overlay for footprint text
    footprintOverlay = document.createElement('canvas');
    footprintOverlay.id = 'footprint-overlay';
    footprintOverlay.style.cssText = 'position:absolute;top:0;left:0;width:100%;height:100%;pointer-events:none;z-index:51;';
    fpContainer.appendChild(footprintOverlay);
    
    // Render footprint overlay
    renderFootprintOverlay();
    
    // Re-render on scroll/zoom
    footprintChart.timeScale().subscribeVisibleLogicalRangeChange((logicalRange) => {
        renderFootprintOverlay();
        
        // Load more history when scrolling left
        if (logicalRange && logicalRange.from < 20 && !isLoadingMoreFootprint) {
            loadMoreFootprintHistory();
        }
    });
    
    // Handle resize
    const resizeObserver = new ResizeObserver(() => {
        if (footprintChart) {
            footprintChart.applyOptions({
                width: fpContainer.clientWidth,
                height: fpContainer.clientHeight,
            });
            renderFootprintOverlay();
        }
    });
    resizeObserver.observe(fpContainer);
    
    // Fit content
    footprintChart.timeScale().fitContent();
}

function renderFootprintOverlay() {
    if (!footprintOverlay || !footprintChart || !footprintCandleSeries || !binanceFootprintData.length) return;
    
    const container = footprintOverlay.parentElement;
    const rect = container.getBoundingClientRect();
    
    footprintOverlay.width = rect.width * window.devicePixelRatio;
    footprintOverlay.height = rect.height * window.devicePixelRatio;
    footprintOverlay.style.width = rect.width + 'px';
    footprintOverlay.style.height = rect.height + 'px';
    
    const ctx = footprintOverlay.getContext('2d');
    ctx.scale(window.devicePixelRatio, window.devicePixelRatio);
    ctx.clearRect(0, 0, rect.width, rect.height);
    
    const timeScale = footprintChart.timeScale();
    const visibleRange = timeScale.getVisibleLogicalRange();
    if (!visibleRange) return;
    
    // Calculate candle width
    const barsCount = Math.max(1, visibleRange.to - visibleRange.from);
    const candleWidth = Math.max(70, Math.min(160, (rect.width - 80) / barsCount * 0.92));
    const halfWidth = candleWidth / 2;
    
    // Find max volume for delta bar scaling
    let maxVol = 1;
    let maxDelta = 1;
    binanceFootprintData.forEach(c => {
        if (c.levels) {
            c.levels.forEach(l => {
                const total = (l.buyVol || 0) + (l.sellVol || 0);
                if (total > maxVol) maxVol = total;
                const delta = Math.abs((l.buyVol || 0) - (l.sellVol || 0));
                if (delta > maxDelta) maxDelta = delta;
            });
        }
    });
    
    let renderedCandles = 0;
    
    // Draw footprint for each visible candle
    binanceFootprintData.forEach(candle => {
        const x = timeScale.timeToCoordinate(candle.timestamp);
        if (x === null || x < -halfWidth || x > rect.width - 60) return;
        
        if (!candle.levels || candle.levels.length === 0) return;
        
        // Sort levels by price (high to low)
        const sortedLevels = [...candle.levels].sort((a, b) => b.price - a.price);
        if (sortedLevels.length === 0) return;
        
        const highestPrice = sortedLevels[0].price;
        const lowestPrice = sortedLevels[sortedLevels.length - 1].price;
        
        const topY = footprintCandleSeries.priceToCoordinate(highestPrice);
        const bottomY = footprintCandleSeries.priceToCoordinate(lowestPrice);
        
        if (topY === null || bottomY === null) return;
        
        renderedCandles++;
        
        // Row height calculation
        const totalHeight = Math.abs(bottomY - topY);
        const rowHeight = Math.max(16, Math.min(24, (totalHeight / sortedLevels.length) + 4));
        const fontSize = Math.max(9, Math.min(12, rowHeight - 6));
        const deltaBarWidth = 8;
        
        // Determine candle direction
        const isBullish = candle.close >= candle.open;
        
        // Draw each price level
        sortedLevels.forEach((level, idx) => {
            const levelY = footprintCandleSeries.priceToCoordinate(level.price);
            if (levelY === null) return;
            
            const buyVol = level.buyVol || 0;
            const sellVol = level.sellVol || 0;
            const totalVol = buyVol + sellVol;
            const delta = buyVol - sellVol;
            const imbalance = totalVol > 0 ? delta / totalVol : 0;
            
            // Row boundaries
            const rowTop = levelY - rowHeight / 2;
            const rowLeft = x - halfWidth + deltaBarWidth + 2;
            const rowWidth = candleWidth - deltaBarWidth - 4;
            
            // Background color based on imbalance (dark theme)
            let bgColor;
            if (Math.abs(imbalance) > 0.3) {
                if (imbalance > 0) {
                    // More buys - green shades
                    const intensity = Math.min(1, Math.abs(imbalance));
                    bgColor = `rgba(34, 197, 94, ${0.15 + intensity * 0.35})`; // Dark green
                } else {
                    // More sells - red shades
                    const intensity = Math.min(1, Math.abs(imbalance));
                    bgColor = `rgba(239, 68, 68, ${0.15 + intensity * 0.35})`; // Dark red
                }
            } else {
                bgColor = 'rgba(40, 40, 50, 0.9)'; // Neutral dark gray
            }
            
            // Draw row background
            ctx.fillStyle = bgColor;
            ctx.fillRect(rowLeft, rowTop, rowWidth, rowHeight - 1);
            
            // Draw row border
            const isTop = idx === 0;
            const isBottom = idx === sortedLevels.length - 1;
            ctx.strokeStyle = isBullish ? '#22c55e' : '#ef4444';
            ctx.lineWidth = (isTop || isBottom) ? 2 : 1;
            ctx.strokeRect(rowLeft, rowTop, rowWidth, rowHeight - 1);
            
            // Draw delta bar on left side
            if (totalVol > 0) {
                const barHeight = rowHeight - 2;
                const barWidth = Math.max(2, (Math.abs(delta) / maxDelta) * deltaBarWidth);
                ctx.fillStyle = delta >= 0 ? '#22c55e' : '#ef4444';
                ctx.fillRect(x - halfWidth, rowTop + 1, barWidth, barHeight - 1);
            }
            
            // Draw buy x sell text (blue for buy, red for sell - NinjaTrader style)
            ctx.font = `bold ${fontSize}px monospace`;
            ctx.textBaseline = 'middle';
            const textY = levelY;
            
            const buyText = formatFootprintVol(buyVol);
            const sellText = formatFootprintVol(sellVol);
            
            // Buy volume (left) - white text
            ctx.fillStyle = '#ffffff';
            ctx.textAlign = 'right';
            ctx.fillText(buyText, x - 4, textY);
            
            // Separator
            ctx.fillStyle = '#9ca3af';
            ctx.textAlign = 'center';
            ctx.fillText('x', x, textY);
            
            // Sell volume (right) - white text
            ctx.fillStyle = '#ffffff';
            ctx.textAlign = 'left';
            ctx.fillText(sellText, x + 4, textY);
        });
        
        // Draw candle delta at bottom
        const delta = candle.delta || 0;
        const deltaY = bottomY + rowHeight / 2 + 8;
        if (deltaY < rect.height - 50) {
            ctx.font = 'bold 11px monospace';
            ctx.fillStyle = delta >= 0 ? '#166534' : '#991b1b';
            ctx.textAlign = 'center';
            ctx.textBaseline = 'top';
            const deltaText = (delta >= 0 ? '' : '') + formatFootprintVol(delta);
            ctx.fillText(deltaText, x, deltaY);
        }
    });
    
    // Draw header legend (dark theme)
    ctx.fillStyle = 'rgba(15, 15, 20, 0.95)';
    ctx.fillRect(5, 5, 380, 28);
    ctx.strokeStyle = '#333';
    ctx.lineWidth = 1;
    ctx.strokeRect(5, 5, 380, 28);
    
    const symbol = document.getElementById('symbol').value.toUpperCase();
    ctx.font = 'bold 13px Inter';
    ctx.fillStyle = '#ffffff';
    ctx.textAlign = 'left';
    ctx.textBaseline = 'middle';
    const timeframe = document.getElementById('timeframe').value;
    ctx.fillText(`${symbol} Orderflow Footprint (${timeframe})`, 12, 19);
    
    // Legend
    ctx.font = 'bold 11px Inter';
    ctx.fillStyle = '#22d3ee';
    ctx.fillText('BUY', 230, 19);
    ctx.fillStyle = '#9ca3af';
    ctx.fillText('x', 265, 19);
    ctx.fillStyle = '#f87171';
    ctx.fillText('SELL', 278, 19);
    ctx.fillStyle = '#6b7280';
    ctx.font = '10px Inter';
    ctx.fillText(`| ${renderedCandles} candles`, 320, 19);
}

function formatFootprintVol(vol) {
    if (vol === 0) return '0';
    if (Math.abs(vol) >= 1000000) return (vol / 1000000).toFixed(1) + 'M';
    if (Math.abs(vol) >= 1000) return (vol / 1000).toFixed(1) + 'K';
    if (Math.abs(vol) >= 100) return Math.round(vol).toString();
    return vol.toFixed(1);
}

// ============================================================================
// VOLUME PROFILE HISTOGRAM (On-Chart Overlay - Moves with Candles)
// ============================================================================

let vpOverlayCanvas = null;
let vpOverlayCtx = null;
let currentVPProfiles = []; // Array of VP profiles to render
let vpOverlaySubscribed = false;

// Colors for different VP profiles (cycle through for multiple timeframes)
const vpProfileColors = [
    { va: 'rgba(139, 92, 246, 0.4)', outside: 'rgba(100, 116, 139, 0.25)', poc: 'rgba(250, 204, 21, 0.9)', border: 'rgba(139, 92, 246, 0.6)' },
    { va: 'rgba(59, 130, 246, 0.4)', outside: 'rgba(100, 116, 139, 0.25)', poc: 'rgba(250, 204, 21, 0.9)', border: 'rgba(59, 130, 246, 0.6)' },
    { va: 'rgba(16, 185, 129, 0.4)', outside: 'rgba(100, 116, 139, 0.25)', poc: 'rgba(250, 204, 21, 0.9)', border: 'rgba(16, 185, 129, 0.6)' },
    { va: 'rgba(244, 63, 94, 0.4)', outside: 'rgba(100, 116, 139, 0.25)', poc: 'rgba(250, 204, 21, 0.9)', border: 'rgba(244, 63, 94, 0.6)' },
];

function renderVolumeProfileOverlay(vpData, candles, profileIndex) {
    if (!chart || !candleSeries || !candles || candles.length === 0) return;
    
    // Add to profiles array
    currentVPProfiles.push({ data: vpData, index: profileIndex });
    
    // Create canvas if not exists
    if (!vpOverlayCanvas) {
        vpOverlayCanvas = document.createElement('canvas');
        vpOverlayCanvas.id = 'vp-overlay';
        vpOverlayCanvas.style.position = 'absolute';
        vpOverlayCanvas.style.left = '0';
        vpOverlayCanvas.style.top = '0';
        vpOverlayCanvas.style.pointerEvents = 'none';
        vpOverlayCanvas.style.zIndex = '5'; // Below price lines but above candles
        
        const chartContainer = document.getElementById('chart');
        if (chartContainer) {
            chartContainer.style.position = 'relative';
            chartContainer.appendChild(vpOverlayCanvas);
        }
    }
    
    // Size the canvas
    const chartContainer = document.getElementById('chart');
    if (!chartContainer) return;
    
    const rect = chartContainer.getBoundingClientRect();
    vpOverlayCanvas.width = rect.width;
    vpOverlayCanvas.height = rect.height;
    vpOverlayCanvas.style.width = rect.width + 'px';
    vpOverlayCanvas.style.height = rect.height + 'px';
    
    vpOverlayCtx = vpOverlayCanvas.getContext('2d');
    
    // Draw all profiles
    drawAllVPOverlays();
    
    // Subscribe to chart changes to redraw
    if (!vpOverlaySubscribed) {
        chart.subscribeCrosshairMove(() => {
            if (showVolumeProfile && currentVPProfiles.length > 0) {
                drawAllVPOverlays();
            }
        });
        chart.timeScale().subscribeVisibleLogicalRangeChange(() => {
            if (showVolumeProfile && currentVPProfiles.length > 0) {
                drawAllVPOverlays();
            }
        });
        vpOverlaySubscribed = true;
    }
}

function drawAllVPOverlays() {
    if (!vpOverlayCtx || !candleSeries) return;
    
    vpOverlayCtx.clearRect(0, 0, vpOverlayCanvas.width, vpOverlayCanvas.height);
    
    // Draw structure VPs (Order Block zones with VP)
    drawStructureVPOverlays();
}

function drawSingleVPOverlay(vpData, profileIndex) {
    if (!vpOverlayCtx || !candleSeries) return;
    
    const priceLevels = vpData.price_levels || [];
    if (priceLevels.length === 0) return;
    
    // Get colors for this profile
    const colors = vpProfileColors[profileIndex % vpProfileColors.length];
    
    // Parse session start/end times to get X coordinates on chart
    let startX, endX;
    
    if (vpData.session_start && vpData.session_end) {
        // Parse ISO timestamps to unix seconds
        const startTime = Math.floor(new Date(vpData.session_start).getTime() / 1000);
        const endTime = Math.floor(new Date(vpData.session_end).getTime() / 1000);
        
        // Convert time to X coordinate using chart's timeScale
        startX = chart.timeScale().timeToCoordinate(startTime);
        endX = chart.timeScale().timeToCoordinate(endTime);
    }
    
    // If no valid time range, skip this profile
    if (startX === null || endX === null || startX === undefined || endX === undefined) {
        return;
    }
    
    // Calculate histogram width based on time range (bars extend from right edge leftward)
    const timeRangeWidth = Math.abs(endX - startX);
    const histogramMaxWidth = Math.max(timeRangeWidth * 0.8, 50); // 80% of time range, min 50px
    
    // Get the tick size (price step between levels)
    const tickSize = priceLevels.length > 1 ? Math.abs(priceLevels[1].price - priceLevels[0].price) : 1;
    
    // Draw semi-transparent background for the VP region
    const minPrice = Math.min(...priceLevels.map(l => l.price));
    const maxPrice = Math.max(...priceLevels.map(l => l.price));
    const topY = candleSeries.priceToCoordinate(maxPrice + tickSize);
    const bottomY = candleSeries.priceToCoordinate(minPrice - tickSize);
    
    if (topY !== null && bottomY !== null) {
        vpOverlayCtx.fillStyle = 'rgba(17, 24, 39, 0.3)';
        vpOverlayCtx.fillRect(Math.min(startX, endX), topY, timeRangeWidth, bottomY - topY);
        
        // Draw border around VP region
        vpOverlayCtx.strokeStyle = colors.border;
        vpOverlayCtx.lineWidth = 1;
        vpOverlayCtx.setLineDash([4, 4]);
        vpOverlayCtx.strokeRect(Math.min(startX, endX), topY, timeRangeWidth, bottomY - topY);
        vpOverlayCtx.setLineDash([]);
    }
    
    // Draw histogram bars from the LEFT edge of the time range (extending right)
    const barStartX = Math.min(startX, endX); // Left edge of time range
    
    priceLevels.forEach(level => {
        const y = candleSeries.priceToCoordinate(level.price);
        if (y === null || y < 0 || y > vpOverlayCanvas.height) return;
        
        // Calculate bar width based on volume percentage
        const barWidth = (level.volume_pct / 100) * histogramMaxWidth;
        
        // Determine bar color
        let barColor;
        if (level.is_poc) {
            barColor = colors.poc;
        } else if (level.in_va) {
            barColor = colors.va;
        } else {
            barColor = colors.outside;
        }
        
        // Calculate bar height
        const yNext = candleSeries.priceToCoordinate(level.price - tickSize);
        let barHeight = 3;
        if (yNext !== null && y !== null) {
            barHeight = Math.max(2, Math.abs(yNext - y) * 0.85);
        }
        
        // Draw bar extending RIGHT from the left edge
        vpOverlayCtx.fillStyle = barColor;
        vpOverlayCtx.fillRect(barStartX, y - barHeight/2, barWidth, barHeight);
        
        // Highlight POC bar
        if (level.is_poc) {
            vpOverlayCtx.strokeStyle = '#facc15';
            vpOverlayCtx.lineWidth = 1.5;
            vpOverlayCtx.strokeRect(barStartX, y - barHeight/2, barWidth, barHeight);
        }
    });
    
    // Draw POC, VAH, VAL horizontal lines across the time range
    const drawLevelLine = (price, label, color, lineStyle) => {
        const y = candleSeries.priceToCoordinate(price);
        if (y === null || y < 0 || y > vpOverlayCanvas.height) return;
        
        vpOverlayCtx.strokeStyle = color;
        vpOverlayCtx.lineWidth = label === 'POC' ? 2 : 1;
        vpOverlayCtx.setLineDash(lineStyle);
        
        vpOverlayCtx.beginPath();
        vpOverlayCtx.moveTo(Math.min(startX, endX), y);
        vpOverlayCtx.lineTo(Math.max(startX, endX), y);
        vpOverlayCtx.stroke();
        vpOverlayCtx.setLineDash([]);
        
        // Draw label at the left edge
        vpOverlayCtx.fillStyle = 'rgba(17, 24, 39, 0.9)';
        vpOverlayCtx.font = 'bold 9px Inter';
        const labelWidth = vpOverlayCtx.measureText(label).width + 6;
        vpOverlayCtx.fillRect(Math.min(startX, endX) + 2, y - 7, labelWidth, 14);
        
        vpOverlayCtx.fillStyle = color;
        vpOverlayCtx.textAlign = 'left';
        vpOverlayCtx.fillText(label, Math.min(startX, endX) + 5, y + 3);
    };
    
    drawLevelLine(vpData.poc, 'POC', '#facc15', []);
    drawLevelLine(vpData.vah, 'VAH', '#a78bfa', [4, 4]);
    drawLevelLine(vpData.val, 'VAL', '#a78bfa', [4, 4]);
    
    // Draw timeframe label at top of VP region
    if (topY !== null) {
        const timeframeLabel = vpData.timeframe || vpData.session_type || 'VP';
        vpOverlayCtx.fillStyle = 'rgba(17, 24, 39, 0.9)';
        vpOverlayCtx.font = 'bold 10px Inter';
        const tfLabelWidth = vpOverlayCtx.measureText(timeframeLabel).width + 8;
        vpOverlayCtx.fillRect(Math.min(startX, endX) + 2, topY + 2, tfLabelWidth, 16);
        
        vpOverlayCtx.fillStyle = colors.border;
        vpOverlayCtx.textAlign = 'left';
        vpOverlayCtx.fillText(timeframeLabel, Math.min(startX, endX) + 6, topY + 13);
    }
}

function removeVolumeProfileOverlays() {
    if (vpOverlayCanvas) {
        vpOverlayCanvas.remove();
        vpOverlayCanvas = null;
        vpOverlayCtx = null;
    }
    currentVPProfiles = [];
    currentStructureVPs = [];
}

// ============================================================================
// STRUCTURE-BASED VOLUME PROFILE (Consolidation → Impulsive Move)
// ============================================================================

let currentStructureVPs = []; // Array of structure VP data

// Colors for structure VPs based on direction
const structureVPColors = {
    bullish: { 
        zone: 'rgba(34, 197, 94, 0.25)', 
        border: 'rgba(34, 197, 94, 0.7)', 
        poc: 'rgba(250, 204, 21, 0.9)',
        va: 'rgba(34, 197, 94, 0.4)',
        label: '#22c55e'
    },
    bearish: { 
        zone: 'rgba(239, 68, 68, 0.25)', 
        border: 'rgba(239, 68, 68, 0.7)', 
        poc: 'rgba(250, 204, 21, 0.9)',
        va: 'rgba(239, 68, 68, 0.4)',
        label: '#ef4444'
    }
};

async function loadStructureVP() {
    if (!showVolumeProfile) return;
    
    const symbol = document.getElementById('symbol').value.toUpperCase();
    
    try {
        const res = await fetchWithExchange(`/api/chart/structure-vp?symbol=${symbol}`);
        if (!res.ok) return;
        
        const data = await res.json();
        if (!data.structures || data.structures.length === 0) {
            console.log('No structure VPs found for', symbol);
            return;
        }
        
        currentStructureVPs = data.structures;
        console.log(`Loaded ${currentStructureVPs.length} structure VPs for ${symbol}`);
        
        // Create canvas if not exists
        if (!vpOverlayCanvas) {
            vpOverlayCanvas = document.createElement('canvas');
            vpOverlayCanvas.id = 'vp-overlay';
            vpOverlayCanvas.style.position = 'absolute';
            vpOverlayCanvas.style.left = '0';
            vpOverlayCanvas.style.top = '0';
            vpOverlayCanvas.style.pointerEvents = 'none';
            vpOverlayCanvas.style.zIndex = '5';
            
            const chartContainer = document.getElementById('chart');
            if (chartContainer) {
                chartContainer.style.position = 'relative';
                chartContainer.appendChild(vpOverlayCanvas);
            }
        }
        
        // Size the canvas
        const chartContainer = document.getElementById('chart');
        if (!chartContainer) return;
        
        const rect = chartContainer.getBoundingClientRect();
        vpOverlayCanvas.width = rect.width;
        vpOverlayCanvas.height = rect.height;
        vpOverlayCanvas.style.width = rect.width + 'px';
        vpOverlayCanvas.style.height = rect.height + 'px';
        
        vpOverlayCtx = vpOverlayCanvas.getContext('2d');
        
        // Subscribe to chart changes to redraw
        if (!vpOverlaySubscribed && chart) {
            chart.subscribeCrosshairMove(() => {
                if (showVolumeProfile && currentStructureVPs.length > 0) {
                    drawAllVPOverlays();
                }
            });
            chart.timeScale().subscribeVisibleLogicalRangeChange(() => {
                if (showVolumeProfile && currentStructureVPs.length > 0) {
                    drawAllVPOverlays();
                }
            });
            vpOverlaySubscribed = true;
        }
        
        // Draw all overlays
        drawAllVPOverlays();
    } catch (err) {
        console.error('Failed to load structure VP:', err);
    }
}

function drawStructureVPOverlays() {
    if (!vpOverlayCtx || currentStructureVPs.length === 0 || !candleSeries) return;
    
    currentStructureVPs.forEach((svp, index) => {
        drawSingleStructureVP(svp, index);
    });
}

function drawSingleStructureVP(svp, index) {
    if (!vpOverlayCtx || !candleSeries) return;
    
    // Get colors based on direction
    const colors = structureVPColors[svp.direction] || structureVPColors.bullish;
    
    // Parse start/end times
    if (!svp.start_time || !svp.end_time) return;
    
    const startTime = Math.floor(new Date(svp.start_time).getTime() / 1000);
    const endTime = Math.floor(new Date(svp.end_time).getTime() / 1000);
    
    // Convert time to X coordinates
    const startX = chart.timeScale().timeToCoordinate(startTime);
    const endX = chart.timeScale().timeToCoordinate(endTime);
    
    if (startX === null || endX === null) return;
    
    const timeRangeWidth = Math.abs(endX - startX);
    const leftX = Math.min(startX, endX);
    
    // Get price levels for histogram
    const priceLevels = svp.price_levels || [];
    if (priceLevels.length === 0) return;
    
    // Calculate histogram dimensions
    const histogramMaxWidth = Math.max(timeRangeWidth * 0.8, 50);
    const tickSize = priceLevels.length > 1 ? Math.abs(priceLevels[1].price - priceLevels[0].price) : 1;
    
    // Get min/max prices for background
    const minPrice = Math.min(...priceLevels.map(l => l.price));
    const maxPrice = Math.max(...priceLevels.map(l => l.price));
    const topY = candleSeries.priceToCoordinate(maxPrice + tickSize);
    const bottomY = candleSeries.priceToCoordinate(minPrice - tickSize);
    
    if (topY !== null && bottomY !== null) {
        // Draw semi-transparent background for the VP region
        vpOverlayCtx.fillStyle = 'rgba(17, 24, 39, 0.3)';
        vpOverlayCtx.fillRect(leftX, topY, timeRangeWidth, bottomY - topY);
        
        // Draw border around VP region
        vpOverlayCtx.strokeStyle = colors.border;
        vpOverlayCtx.lineWidth = 1;
        vpOverlayCtx.setLineDash([4, 4]);
        vpOverlayCtx.strokeRect(leftX, topY, timeRangeWidth, bottomY - topY);
        vpOverlayCtx.setLineDash([]);
    }
    
    // Draw histogram bars from the LEFT edge (extending right)
    priceLevels.forEach(level => {
        const y = candleSeries.priceToCoordinate(level.price);
        if (y === null || y < 0 || y > vpOverlayCanvas.height) return;
        
        // Calculate bar width based on volume percentage
        const barWidth = (level.volume_pct / 100) * histogramMaxWidth;
        
        // Determine bar color
        let barColor;
        if (level.is_poc) {
            barColor = colors.poc;
        } else if (level.in_va) {
            barColor = colors.va;
        } else {
            barColor = 'rgba(100, 116, 139, 0.25)'; // Outside VA
        }
        
        // Calculate bar height
        const yNext = candleSeries.priceToCoordinate(level.price - tickSize);
        let barHeight = 3;
        if (yNext !== null && y !== null) {
            barHeight = Math.max(2, Math.abs(yNext - y) * 0.85);
        }
        
        // Draw bar extending RIGHT from the left edge
        vpOverlayCtx.fillStyle = barColor;
        vpOverlayCtx.fillRect(leftX, y - barHeight/2, barWidth, barHeight);
        
        // Highlight POC bar with border
        if (level.is_poc) {
            vpOverlayCtx.strokeStyle = '#facc15';
            vpOverlayCtx.lineWidth = 1.5;
            vpOverlayCtx.strokeRect(leftX, y - barHeight/2, barWidth, barHeight);
        }
    });
    
    // Draw POC, VAH, VAL horizontal lines across the time range
    const drawLevelLine = (price, label, color, lineStyle) => {
        if (!price) return;
        const y = candleSeries.priceToCoordinate(price);
        if (y === null || y < 0 || y > vpOverlayCanvas.height) return;
        
        vpOverlayCtx.strokeStyle = color;
        vpOverlayCtx.lineWidth = label === 'POC' ? 2 : 1;
        vpOverlayCtx.setLineDash(lineStyle);
        
        vpOverlayCtx.beginPath();
        vpOverlayCtx.moveTo(leftX, y);
        vpOverlayCtx.lineTo(leftX + timeRangeWidth, y);
        vpOverlayCtx.stroke();
        vpOverlayCtx.setLineDash([]);
        
        // Draw label at the left edge
        vpOverlayCtx.fillStyle = 'rgba(17, 24, 39, 0.9)';
        vpOverlayCtx.font = 'bold 9px Inter';
        const labelWidth = vpOverlayCtx.measureText(label).width + 6;
        vpOverlayCtx.fillRect(leftX + 2, y - 7, labelWidth, 14);
        
        vpOverlayCtx.fillStyle = color;
        vpOverlayCtx.textAlign = 'left';
        vpOverlayCtx.fillText(label, leftX + 5, y + 3);
    };
    
    drawLevelLine(svp.poc, 'POC', '#facc15', []);
    drawLevelLine(svp.vah, 'VAH', colors.border, [4, 4]);
    drawLevelLine(svp.val, 'VAL', colors.border, [4, 4]);
    
    // Draw direction label and info at top of VP region
    if (topY !== null) {
        const arrow = svp.direction === 'bullish' ? '▲' : '▼';
        const dirLabel = `${arrow} OB`;
        const mitigatedLabel = svp.is_mitigated ? ' (mitigated)' : '';
        const strengthLabel = svp.strength ? ` ${svp.strength.toFixed(1)}x` : '';
        const fullLabel = dirLabel + strengthLabel + mitigatedLabel;
        
        vpOverlayCtx.fillStyle = 'rgba(17, 24, 39, 0.9)';
        vpOverlayCtx.font = 'bold 10px Inter';
        const tfLabelWidth = vpOverlayCtx.measureText(fullLabel).width + 8;
        vpOverlayCtx.fillRect(leftX + 2, topY + 2, tfLabelWidth, 16);
        
        vpOverlayCtx.fillStyle = colors.label;
        vpOverlayCtx.textAlign = 'left';
        vpOverlayCtx.fillText(fullLabel, leftX + 6, topY + 13);
    }
}

// Update overlay on chart resize
window.addEventListener('resize', () => {
    if (showVolumeProfile && currentStructureVPs.length > 0 && chart && vpOverlayCanvas) {
        const chartContainer = document.getElementById('chart');
        if (chartContainer) {
            const rect = chartContainer.getBoundingClientRect();
            vpOverlayCanvas.width = rect.width;
            vpOverlayCanvas.height = rect.height;
            vpOverlayCanvas.style.width = rect.width + 'px';
            vpOverlayCanvas.style.height = rect.height + 'px';
            drawAllVPOverlays();
        }
    }
});
