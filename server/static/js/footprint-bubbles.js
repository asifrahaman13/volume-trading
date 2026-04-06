// Real-time Footprint Bubble Chart - Fabio Valentini Style
// Bubbles appear directly on the candlestick chart at each price level

let footprintWS = null;
let footprintBubbleCanvas = null;
let footprintBubbleCtx = null;
let realtimeBubbles = new Map(); // price -> {buyVol, sellVol, lastUpdate}
let realtimeCandle = null;
let bubbleAnimationFrame = null;
let bubbleResizeObserver = null;

// Configuration
const BUBBLE_CONFIG = {
    maxBubbleSize: 24,      // Maximum bubble radius in pixels
    minBubbleSize: 4,       // Minimum bubble radius
    fadeTime: 15000,        // Time for bubbles to fade (ms)
    buyColor: '#22c55e',    // Green for buyers
    sellColor: '#ef4444',   // Red for sellers
    neutralColor: '#6b7280', // Gray for balanced
};

// Connect to footprint WebSocket
function connectFootprintWS(symbol) {
    if (footprintWS) {
        footprintWS.close();
    }
    
    const wsProtocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const wsUrl = `${wsProtocol}//${window.location.host}/ws/footprint?symbol=${symbol}`;
    
    console.log('Connecting to footprint WebSocket:', wsUrl);
    
    footprintWS = new WebSocket(wsUrl);
    
    footprintWS.onopen = () => {
        console.log('✅ Footprint WebSocket connected for', symbol);
        updateFootprintStatus('connected');
    };
    
    footprintWS.onmessage = (event) => {
        try {
            const data = JSON.parse(event.data);
            handleFootprintMessage(data);
        } catch (err) {
            console.error('Failed to parse footprint message:', err);
        }
    };
    
    footprintWS.onclose = () => {
        console.log('Footprint WebSocket closed');
        updateFootprintStatus('disconnected');
        setTimeout(() => {
            if (showRealtimeBubbles) {
                const symbol = document.getElementById('symbol').value;
                connectFootprintWS(symbol);
            }
        }, 3000);
    };
    
    footprintWS.onerror = (err) => {
        console.error('Footprint WebSocket error:', err);
        updateFootprintStatus('error');
    };
}

// Disconnect from footprint WebSocket
function disconnectFootprintWS() {
    if (footprintWS) {
        footprintWS.close();
        footprintWS = null;
    }
    realtimeBubbles.clear();
    realtimeCandle = null;
}

// Handle incoming footprint messages
function handleFootprintMessage(data) {
    if (data.type === 'trade') {
        addTradeToBubbles(data.trade);
    } else if (data.type === 'candle') {
        updateCandleData(data.candle);
    }
}

// Add a single trade to the bubble map
function addTradeToBubbles(trade) {
    const price = roundToTick(trade.price);
    
    let bubble = realtimeBubbles.get(price);
    if (!bubble) {
        bubble = { buyVol: 0, sellVol: 0, lastUpdate: Date.now(), trades: [] };
        realtimeBubbles.set(price, bubble);
    }
    
    if (trade.isBuyer) {
        bubble.buyVol += trade.quantity;
    } else {
        bubble.sellVol += trade.quantity;
    }
    bubble.lastUpdate = Date.now();
    
    // Keep recent trades for splash animation
    bubble.trades.push({
        qty: trade.quantity,
        isBuyer: trade.isBuyer,
        time: Date.now()
    });
    
    if (bubble.trades.length > 10) {
        bubble.trades.shift();
    }
    
    requestBubbleRender();
}

// Update candle data from server
function updateCandleData(candle) {
    realtimeCandle = candle;
    
    if (candle.bubbles) {
        candle.bubbles.forEach(b => {
            let existing = realtimeBubbles.get(b.price);
            if (!existing) {
                existing = { buyVol: 0, sellVol: 0, lastUpdate: Date.now(), trades: [] };
                realtimeBubbles.set(b.price, existing);
            }
            existing.buyVol = b.buyVol;
            existing.sellVol = b.sellVol;
            existing.lastUpdate = Date.now();
        });
    }
    
    requestBubbleRender();
}

// Round price to tick size
function roundToTick(price) {
    const tickSize = getTickSize(price);
    return Math.round(price / tickSize) * tickSize;
}

// Get appropriate tick size based on price
function getTickSize(price) {
    if (price >= 10000) return 1.0;
    if (price >= 1000) return 0.1;
    if (price >= 100) return 0.01;
    if (price >= 10) return 0.001;
    if (price >= 1) return 0.0001;
    if (price >= 0.1) return 0.00001;
    return 0.000001;
}

// Request bubble render (debounced)
let renderRequested = false;
function requestBubbleRender() {
    if (!renderRequested) {
        renderRequested = true;
        requestAnimationFrame(() => {
            renderRequested = false;
            renderBubbles();
        });
    }
}

// Create bubble canvas overlay on the main chart
function createBubbleCanvas() {
    const chartContainer = document.getElementById('chart');
    if (!chartContainer) return;
    
    const existing = document.getElementById('footprint-bubble-canvas');
    if (existing) existing.remove();
    
    footprintBubbleCanvas = document.createElement('canvas');
    footprintBubbleCanvas.id = 'footprint-bubble-canvas';
    footprintBubbleCanvas.style.cssText = `
        position: absolute;
        top: 0;
        left: 0;
        width: 100%;
        height: 100%;
        pointer-events: none;
        z-index: 10;
    `;
    chartContainer.appendChild(footprintBubbleCanvas);
    
    footprintBubbleCtx = footprintBubbleCanvas.getContext('2d');
    
    bubbleResizeObserver = new ResizeObserver(() => {
        if (footprintBubbleCanvas && chartContainer) {
            const rect = chartContainer.getBoundingClientRect();
            footprintBubbleCanvas.width = rect.width * window.devicePixelRatio;
            footprintBubbleCanvas.height = rect.height * window.devicePixelRatio;
            footprintBubbleCanvas.style.width = rect.width + 'px';
            footprintBubbleCanvas.style.height = rect.height + 'px';
            renderBubbles();
        }
    });
    bubbleResizeObserver.observe(chartContainer);
    
    const rect = chartContainer.getBoundingClientRect();
    footprintBubbleCanvas.width = rect.width * window.devicePixelRatio;
    footprintBubbleCanvas.height = rect.height * window.devicePixelRatio;
    footprintBubbleCanvas.style.width = rect.width + 'px';
    footprintBubbleCanvas.style.height = rect.height + 'px';
    
    // Re-render when chart scrolls/zooms
    if (chart && chart.timeScale) {
        chart.timeScale().subscribeVisibleLogicalRangeChange(() => {
            renderBubbles();
        });
    }
}

// Remove bubble canvas
function removeBubbleCanvas() {
    if (bubbleResizeObserver) {
        bubbleResizeObserver.disconnect();
        bubbleResizeObserver = null;
    }
    if (footprintBubbleCanvas) {
        footprintBubbleCanvas.remove();
        footprintBubbleCanvas = null;
        footprintBubbleCtx = null;
    }
}

// Render bubbles directly on the candlestick chart
function renderBubbles() {
    if (!footprintBubbleCtx || !footprintBubbleCanvas || !candleSeries || !chart) return;
    
    const chartContainer = document.getElementById('chart');
    if (!chartContainer) return;
    
    const rect = chartContainer.getBoundingClientRect();
    const width = rect.width;
    const height = rect.height;
    
    // Reset and clear
    footprintBubbleCtx.setTransform(1, 0, 0, 1, 0, 0);
    footprintBubbleCtx.scale(window.devicePixelRatio, window.devicePixelRatio);
    footprintBubbleCtx.clearRect(0, 0, width, height);
    
    if (realtimeBubbles.size === 0) return;
    
    const timeScale = chart.timeScale();
    
    // Get the last candle time to position bubbles on it
    let lastCandleTime = null;
    if (typeof allCandles !== 'undefined' && allCandles.length > 0) {
        lastCandleTime = allCandles[allCandles.length - 1].time;
    }
    
    if (!lastCandleTime) return;
    
    // Get X coordinate of the last candle
    const candleX = timeScale.timeToCoordinate(lastCandleTime);
    if (candleX === null) return;
    
    // Find max volume for scaling
    let maxVol = 1;
    realtimeBubbles.forEach(bubble => {
        const totalVol = (bubble.buyVol || 0) + (bubble.sellVol || 0);
        if (totalVol > maxVol) maxVol = totalVol;
    });
    
    const now = Date.now();
    
    // Draw bubbles at each price level, centered on the last candle
    realtimeBubbles.forEach((bubble, price) => {
        const y = candleSeries.priceToCoordinate(price);
        if (y === null || y < 10 || y > height - 60) return;
        
        const buyVol = bubble.buyVol || 0;
        const sellVol = bubble.sellVol || 0;
        const totalVol = buyVol + sellVol;
        if (totalVol === 0) return;
        
        // Calculate fade based on time
        const age = now - bubble.lastUpdate;
        const fadeRatio = Math.max(0.3, 1 - age / BUBBLE_CONFIG.fadeTime);
        
        // Calculate bubble size based on total volume
        const radius = BUBBLE_CONFIG.minBubbleSize + 
            (BUBBLE_CONFIG.maxBubbleSize - BUBBLE_CONFIG.minBubbleSize) * Math.sqrt(totalVol / maxVol);
        
        // Draw the bubble on the candle
        drawBubbleOnCandle(footprintBubbleCtx, candleX, y, radius, buyVol, sellVol, fadeRatio);
        
        // Draw splash effects for recent trades
        if (bubble.trades) {
            bubble.trades.forEach(trade => {
                const tradeAge = now - trade.time;
                if (tradeAge < 400) {
                    const splashAlpha = (1 - tradeAge / 400) * 0.7;
                    const splashRadius = radius * (1 + tradeAge / 200);
                    const splashColor = trade.isBuyer ? BUBBLE_CONFIG.buyColor : BUBBLE_CONFIG.sellColor;
                    
                    footprintBubbleCtx.beginPath();
                    footprintBubbleCtx.arc(candleX, y, splashRadius, 0, Math.PI * 2);
                    footprintBubbleCtx.strokeStyle = adjustAlpha(splashColor, splashAlpha);
                    footprintBubbleCtx.lineWidth = 2;
                    footprintBubbleCtx.stroke();
                }
            });
        }
    });
    
    // Draw legend
    drawBubbleLegend(width);
    
    // Clean up old bubbles
    cleanupOldBubbles();
}

// Draw a bubble showing buy/sell proportions (pie chart style)
function drawBubbleOnCandle(ctx, x, y, radius, buyVol, sellVol, fadeRatio) {
    if (radius < 2) return;
    
    const totalVol = buyVol + sellVol;
    if (totalVol === 0) return;
    
    const alpha = 0.85 * fadeRatio;
    
    if (buyVol > 0 && sellVol > 0) {
        // Draw split bubble - proportional pie chart
        const buyAngle = (buyVol / totalVol) * Math.PI * 2;
        
        // Buy portion (green)
        ctx.beginPath();
        ctx.moveTo(x, y);
        ctx.arc(x, y, radius, -Math.PI / 2, -Math.PI / 2 + buyAngle);
        ctx.closePath();
        ctx.fillStyle = adjustAlpha(BUBBLE_CONFIG.buyColor, alpha);
        ctx.fill();
        
        // Sell portion (red)
        ctx.beginPath();
        ctx.moveTo(x, y);
        ctx.arc(x, y, radius, -Math.PI / 2 + buyAngle, -Math.PI / 2 + Math.PI * 2);
        ctx.closePath();
        ctx.fillStyle = adjustAlpha(BUBBLE_CONFIG.sellColor, alpha);
        ctx.fill();
        
        // Border
        ctx.beginPath();
        ctx.arc(x, y, radius, 0, Math.PI * 2);
        ctx.strokeStyle = adjustAlpha('#ffffff', alpha * 0.6);
        ctx.lineWidth = 1;
        ctx.stroke();
        
    } else if (buyVol > 0) {
        // Only buyers - full green
        ctx.beginPath();
        ctx.arc(x, y, radius, 0, Math.PI * 2);
        ctx.fillStyle = adjustAlpha(BUBBLE_CONFIG.buyColor, alpha);
        ctx.fill();
        ctx.strokeStyle = adjustAlpha(BUBBLE_CONFIG.buyColor, alpha + 0.2);
        ctx.lineWidth = 1.5;
        ctx.stroke();
    } else {
        // Only sellers - full red
        ctx.beginPath();
        ctx.arc(x, y, radius, 0, Math.PI * 2);
        ctx.fillStyle = adjustAlpha(BUBBLE_CONFIG.sellColor, alpha);
        ctx.fill();
        ctx.strokeStyle = adjustAlpha(BUBBLE_CONFIG.sellColor, alpha + 0.2);
        ctx.lineWidth = 1.5;
        ctx.stroke();
    }
    
    // Volume text for larger bubbles
    if (radius > 12) {
        ctx.font = `bold ${Math.max(7, radius * 0.4)}px monospace`;
        ctx.fillStyle = `rgba(255, 255, 255, ${alpha})`;
        ctx.textAlign = 'center';
        ctx.textBaseline = 'middle';
        ctx.fillText(formatVolume(totalVol), x, y);
    }
}

// Adjust color alpha
function adjustAlpha(color, alpha) {
    const hex = color.replace('#', '');
    const r = parseInt(hex.substr(0, 2), 16);
    const g = parseInt(hex.substr(2, 2), 16);
    const b = parseInt(hex.substr(4, 2), 16);
    return `rgba(${r}, ${g}, ${b}, ${Math.min(1, Math.max(0, alpha))})`;
}

// Format volume for display
function formatVolume(vol) {
    if (vol >= 1000000) return (vol / 1000000).toFixed(1) + 'M';
    if (vol >= 1000) return (vol / 1000).toFixed(1) + 'K';
    if (vol >= 1) return vol.toFixed(0);
    return vol.toFixed(2);
}

// Draw legend
function drawBubbleLegend(width) {
    const ctx = footprintBubbleCtx;
    const legendX = 10;
    const legendY = 10;
    
    ctx.fillStyle = 'rgba(10, 10, 15, 0.9)';
    ctx.beginPath();
    ctx.roundRect(legendX, legendY, 170, 65, 6);
    ctx.fill();
    ctx.strokeStyle = '#333';
    ctx.lineWidth = 1;
    ctx.stroke();
    
    ctx.font = 'bold 10px Inter';
    ctx.fillStyle = '#fff';
    ctx.textAlign = 'left';
    ctx.textBaseline = 'top';
    ctx.fillText('Live Orderflow', legendX + 10, legendY + 8);
    
    // Buy indicator
    ctx.beginPath();
    ctx.arc(legendX + 18, legendY + 30, 7, 0, Math.PI * 2);
    ctx.fillStyle = BUBBLE_CONFIG.buyColor;
    ctx.fill();
    ctx.font = '9px Inter';
    ctx.fillStyle = '#aaa';
    ctx.textBaseline = 'middle';
    ctx.fillText('Buyers (Market Buy)', legendX + 32, legendY + 30);
    
    // Sell indicator
    ctx.beginPath();
    ctx.arc(legendX + 18, legendY + 48, 7, 0, Math.PI * 2);
    ctx.fillStyle = BUBBLE_CONFIG.sellColor;
    ctx.fill();
    ctx.fillStyle = '#aaa';
    ctx.fillText('Sellers (Market Sell)', legendX + 32, legendY + 48);
}

// Clean up old bubbles
function cleanupOldBubbles() {
    const now = Date.now();
    const maxAge = BUBBLE_CONFIG.fadeTime * 1.5;
    
    realtimeBubbles.forEach((bubble, price) => {
        if (now - bubble.lastUpdate > maxAge) {
            realtimeBubbles.delete(price);
        }
        if (bubble.trades) {
            bubble.trades = bubble.trades.filter(t => now - t.time < 1000);
        }
    });
}

// Update status indicator
function updateFootprintStatus(status) {
    const statusDot = document.getElementById('connection-status');
    const statusText = document.getElementById('status-text');
    
    if (statusDot && statusText) {
        switch (status) {
            case 'connected':
                statusDot.style.background = '#22c55e';
                statusText.textContent = 'Live Orderflow';
                break;
            case 'disconnected':
                statusDot.style.background = '#f59e0b';
                statusText.textContent = 'Reconnecting...';
                break;
            case 'error':
                statusDot.style.background = '#ef4444';
                statusText.textContent = 'Connection Error';
                break;
        }
    }
}

// Start real-time footprint bubbles
function startRealtimeFootprint() {
    const symbol = document.getElementById('symbol').value;
    if (!symbol) return;
    
    realtimeBubbles.clear();
    createBubbleCanvas();
    connectFootprintWS(symbol);
    
    // Animation loop
    function animate() {
        if (showRealtimeBubbles && footprintBubbleCanvas) {
            renderBubbles();
            bubbleAnimationFrame = requestAnimationFrame(animate);
        }
    }
    bubbleAnimationFrame = requestAnimationFrame(animate);
}

// Stop real-time footprint bubbles
function stopRealtimeFootprint() {
    disconnectFootprintWS();
    removeBubbleCanvas();
    realtimeBubbles.clear();
    
    if (bubbleAnimationFrame) {
        cancelAnimationFrame(bubbleAnimationFrame);
        bubbleAnimationFrame = null;
    }
    
    const statusDot = document.getElementById('connection-status');
    const statusText = document.getElementById('status-text');
    if (statusDot) statusDot.style.background = '#22c55e';
    if (statusText) statusText.textContent = 'Connected';
}

// Export functions
window.startRealtimeFootprint = startRealtimeFootprint;
window.stopRealtimeFootprint = stopRealtimeFootprint;
