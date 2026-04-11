using System.Diagnostics;
using IntelligentPipeline.Models;
using IntelligentPipeline.Services;
using Microsoft.AspNetCore.Mvc;

namespace IntelligentPipeline.Controllers;

public class HomeController(McpClient mcp) : Controller
{
    public async Task<IActionResult> Index(CancellationToken ct)
    {
        ViewBag.PipelineHealthy = await mcp.IsPipelineHealthyAsync(ct);
        ViewBag.DatabaseHealthy = await mcp.IsDatabaseHealthyAsync(ct);
        return View();
    }

    [ResponseCache(Duration = 0, Location = ResponseCacheLocation.None, NoStore = true)]
    public IActionResult Error()
    {
        return View(new ErrorViewModel { RequestId = Activity.Current?.Id ?? HttpContext.TraceIdentifier });
    }
}
