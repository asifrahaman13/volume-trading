// Exchange selection utility for multi-exchange support

const ExchangeManager = {
    currentExchange: null,
    availableExchanges: [],
    defaultExchange: null,

    async init() {
        try {
            const res = await fetch('/api/exchanges');
            const data = await res.json();
            this.availableExchanges = data.exchanges || [];
            this.defaultExchange = data.default || '';
            
            // Check URL parameter first, then localStorage, then default
            const urlParams = new URLSearchParams(window.location.search);
            const urlExchange = urlParams.get('exchange');
            const savedExchange = localStorage.getItem('selectedExchange');
            
            this.currentExchange = urlExchange || savedExchange || this.defaultExchange;
            
            // Validate the exchange exists
            if (!this.availableExchanges.includes(this.currentExchange)) {
                this.currentExchange = this.defaultExchange;
            }
            
            // Save to localStorage for persistence
            if (this.currentExchange) {
                localStorage.setItem('selectedExchange', this.currentExchange);
            }
            
            return this.currentExchange;
        } catch (err) {
            console.error('Failed to load exchanges:', err);
            return null;
        }
    },

    setExchange(exchange) {
        if (this.availableExchanges.includes(exchange)) {
            this.currentExchange = exchange;
            localStorage.setItem('selectedExchange', exchange);
            return true;
        }
        return false;
    },

    getQueryParam() {
        return this.currentExchange ? `exchange=${this.currentExchange}` : '';
    },

    appendToUrl(url) {
        if (!this.currentExchange) return url;
        const separator = url.includes('?') ? '&' : '?';
        return `${url}${separator}exchange=${this.currentExchange}`;
    },

    // Render exchange selector dropdown
    renderSelector(containerId) {
        const container = document.getElementById(containerId);
        if (!container || this.availableExchanges.length === 0) return;

        // If only one exchange, show a label instead of dropdown
        if (this.availableExchanges.length === 1) {
            const label = document.createElement('span');
            label.className = 'exchange-label';
            label.textContent = this.currentExchange.charAt(0).toUpperCase() + this.currentExchange.slice(1);
            container.innerHTML = '';
            container.appendChild(label);
            return;
        }

        const select = document.createElement('select');
        select.id = 'exchange-selector';
        select.className = 'exchange-selector';
        
        this.availableExchanges.forEach(ex => {
            const option = document.createElement('option');
            option.value = ex;
            option.textContent = ex.charAt(0).toUpperCase() + ex.slice(1);
            option.selected = ex === this.currentExchange;
            select.appendChild(option);
        });

        select.addEventListener('change', (e) => {
            this.setExchange(e.target.value);
            window.location.reload();
        });

        const label = document.createElement('label');
        label.textContent = 'Exchange: ';
        label.htmlFor = 'exchange-selector';

        container.innerHTML = '';
        container.appendChild(label);
        container.appendChild(select);
    }
};

// Helper function to make API calls with exchange parameter
async function fetchWithExchange(url, options = {}) {
    const fullUrl = ExchangeManager.appendToUrl(url);
    return fetch(fullUrl, options);
}

// Export for module usage
if (typeof module !== 'undefined' && module.exports) {
    module.exports = { ExchangeManager, fetchWithExchange };
}
