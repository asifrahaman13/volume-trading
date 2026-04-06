// Sidebar toggle for mobile
function toggleSidebar() {
    const sidebar = document.getElementById('sidebar');
    if (sidebar) {
        sidebar.classList.toggle('open');
    }
}

// Load and display trading profile
async function loadTradingProfile() {
    try {
        const response = await fetch('/api/profile');
        const data = await response.json();
        const profileBadge = document.getElementById('trading-profile-badge');
        if (profileBadge) {
            const profile = data.profile || 'default';
            const colors = {
                'scalping': '#ef4444',
                'intraday': '#f59e0b', 
                'swing': '#22c55e',
                'default': '#6b7280'
            };
            profileBadge.textContent = profile.toUpperCase();
            profileBadge.style.backgroundColor = colors[profile] || colors['default'];
            profileBadge.style.display = 'inline-block';
        }
    } catch (err) {
        console.error('Failed to load trading profile:', err);
    }
}

// Search functionality
document.addEventListener('DOMContentLoaded', function() {
    // Load trading profile
    loadTradingProfile();
    
    const searchInput = document.getElementById('search');
    const searchResults = document.getElementById('search-results');
    
    if (!searchInput || !searchResults) return;
    
    let debounceTimer;
    
    searchInput.addEventListener('input', function() {
        clearTimeout(debounceTimer);
        const query = this.value.trim();
        
        if (query.length < 2) {
            searchResults.classList.remove('active');
            return;
        }
        
        debounceTimer = setTimeout(async () => {
            try {
                const response = await fetch(`/api/search?q=${encodeURIComponent(query)}`);
                const results = await response.json();
                
                if (results.length === 0) {
                    searchResults.innerHTML = '<div class="search-result-item">No results found</div>';
                } else {
                    searchResults.innerHTML = results.map(r => 
                        `<div class="search-result-item" onclick="window.location.href='/doc/${r.slug}'">${r.title}</div>`
                    ).join('');
                }
                searchResults.classList.add('active');
            } catch (err) {
                console.error('Search error:', err);
            }
        }, 200);
    });
    
    // Close search results when clicking outside
    document.addEventListener('click', function(e) {
        if (!searchInput.contains(e.target) && !searchResults.contains(e.target)) {
            searchResults.classList.remove('active');
        }
    });
    
    // Keyboard shortcut (Cmd/Ctrl + K)
    document.addEventListener('keydown', function(e) {
        if ((e.metaKey || e.ctrlKey) && e.key === 'k') {
            e.preventDefault();
            searchInput.focus();
        }
        if (e.key === 'Escape') {
            searchResults.classList.remove('active');
            searchInput.blur();
        }
    });
    
    // Syntax highlighting
    if (typeof hljs !== 'undefined') {
        hljs.highlightAll();
    }
});
