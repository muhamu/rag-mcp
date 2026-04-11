using IntelligentPipeline.Services;

var builder = WebApplication.CreateBuilder(args);

// ── Load .env from project root (D:\rag-mcp\.env) ────────────────────────────
// Walks up from the current directory until it finds a .env file.
// This lets `dotnet run` pick up credentials without putting them in
// launchSettings.json or setting system environment variables.
LoadDotEnv();

// ── Override config from environment (env takes priority over .env) ───────────
ApplyEnvToConfig("ANTHROPIC_API_KEY",  "Anthropic:ApiKey");
ApplyEnvToConfig("MCP_PIPELINE_URL",   "Mcp:PipelineUrl");
ApplyEnvToConfig("MCP_DATABASE_URL",   "Mcp:DatabaseUrl");

builder.Services.AddControllersWithViews();
builder.Services.AddHttpClient();

builder.Services.AddSingleton<McpClient>();
builder.Services.AddScoped<ClaudeService>();

// Ensure upload temp directory exists
Directory.CreateDirectory(builder.Configuration["Upload:TempPath"] ?? "uploads");

var app = builder.Build();

if (!app.Environment.IsDevelopment())
{
    app.UseExceptionHandler("/Home/Error");
    app.UseHsts();
}

app.UseHttpsRedirection();
app.UseRouting();
app.UseAuthorization();
app.MapStaticAssets();

app.MapControllerRoute(
    name: "default",
    pattern: "{controller=Home}/{action=Index}/{id?}")
    .WithStaticAssets();

app.Run();

// ── Helpers ───────────────────────────────────────────────────────────────────

void LoadDotEnv()
{
    // Search upward from ContentRootPath (i.e. frontend/) for a .env file.
    var dir = new DirectoryInfo(builder.Environment.ContentRootPath);
    while (dir is not null)
    {
        var envFile = Path.Combine(dir.FullName, ".env");
        if (File.Exists(envFile))
        {
            foreach (var line in File.ReadAllLines(envFile))
            {
                // Skip comments and blank lines
                var trimmed = line.Trim();
                if (trimmed.StartsWith('#') || !trimmed.Contains('=')) continue;

                var idx = trimmed.IndexOf('=');
                var key = trimmed[..idx].Trim();
                var val = trimmed[(idx + 1)..].Trim().Trim('"').Trim('\'');

                // Only set if not already present in environment
                if (string.IsNullOrEmpty(Environment.GetEnvironmentVariable(key)))
                    Environment.SetEnvironmentVariable(key, val);
            }
            Console.WriteLine($"[config] Loaded .env from {envFile}");
            return;
        }
        dir = dir.Parent;
    }
    Console.WriteLine("[config] No .env file found — using environment variables only.");
}

void ApplyEnvToConfig(string envKey, string configKey)
{
    var val = Environment.GetEnvironmentVariable(envKey);
    if (!string.IsNullOrEmpty(val))
        builder.Configuration[configKey] = val;
}
