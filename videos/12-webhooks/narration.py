"""Spoken script, one entry per scene id in build.py. Paragraph breaks ("\n") become longer pauses."""

NARRATION = {
    "intro": (
        "Welcome back! In video five we met the web dashboard. Today, we're going to connect it to everything else, with webhooks.\n"
        "They work both ways. A token lets a git push, a CI pipeline or an alert start a run, with no one signed in. "
        "And a webhook lets gorun tell Slack, Discord, or any URL, when a run starts, fails, finishes, or changes something.\n"
        "Same synthetic voice as before. The servers here are stand-ins on one machine that only sleep, but the dashboard is the real thing."
    ),
    "page": (
        "Everything lives on one page: Webhooks, in the menu at the top right. It's in two halves. "
        "At the top, tokens that start runs. Below, the webhooks gorun posts to. Both are kept in the history database.\n"
        "Making a token starts runs, so it needs a signed-in user, just like the Run button. "
        "Here, we've added ourselves on the Users page, as alice."
    ),
    "token": (
        "Let's make a token for our deploys. Give it a name, github deploy. "
        "Then say which servers it may run on: web one, two and three, our production web servers. Leave it empty for any server.\n"
        "Then say what it runs. Runs this bundle only, deploy. A token tied to a bundle, some tasks, or a schedule can't be talked into anything else. "
        "Or leave it on Runs what the call asks for, and each call picks.\n"
        "Press Add token. And here it is, shown once, with the curl command to call it. "
        "Copy it now. gorun only keeps its SHA two fifty six hash, so nobody can read it back, not even an admin. "
        "If it ever leaks, Revoke stops it at once."
    ),
    "call": (
        "Calling it is one POST, to slash hooks, slash, and the token. No login, no cookie, no body needed.\n"
        "gorun answers two oh two, accepted, with the run's id, the servers, the tasks it's running, and a link to the run. "
        "The token's own target was the deploy bundle, on its three servers, so that's what runs.\n"
        "A call can also choose, in the query string or a JSON body: tasks, a bundle, a schedule, the servers, check for a dry run, or force. "
        "But only within what the token allows. Ask for staging one, a server this token may not use, and the answer is four oh three, with the reason. "
        "Nothing runs."
    ),
    "calls": (
        "Back on the page, every call is listed under Recent calls: when, which token, where it came from, the status, and the run it started. "
        "Refused calls are listed too, with why, so a mis-typed pipeline is easy to spot.\n"
        "Click a run, and it's an ordinary run page. It's marked as started by webhook, with a label naming the token. "
        "And it's in History and Stats like any other run, so you can filter by how runs start."
    ),
    "github": (
        "To hook it up to GitHub, open the repository's settings, then Webhooks, and paste the token's URL as the payload URL, with content type JSON. "
        "gorun ignores the fields it doesn't know, so GitHub's own push payload is fine as it is. "
        "Every push now runs the deploy bundle.\n"
        "From a CI job, it's the same curl, with the token kept in the CI's secrets, never in the repository. "
        "And for a check before merging, add check equals one, and nothing changes on the servers."
    ),
    "outbound": (
        "Now the other direction. Add a webhook takes a name, a URL, and a format. "
        "JSON works with any URL. Slack and Discord send their own message shapes, so paste an incoming webhook URL from either, and pick its name.\n"
        "Then tick the events. Started, when a run starts. Failed, when it fails. Changed, when its tasks changed something. And finished, for any run that ends. "
        "A finished run is posted once, named for the most specific event that fits: failed first, then changed, then finished.\n"
        "Leave the signing secret empty, and gorun makes one, shown once, like the token."
    ),
    "test": (
        "Send a test posts a sample run straight away, and the list shows the answer it got. Two hundred, so the URL works. "
        "If a post gets no answer, a five hundred, or a four twenty nine, gorun tries twice more, and the page shows the last status.\n"
        "Here's our example receiver. The test arrived first. Then we started a deploy with our token, "
        "and the started post came in, then changed, when it finished, with twelve tasks changed on three servers. Each signature checked out."
    ),
    "payload": (
        "This is the JSON a post carries. The event and a one line summary, then the run: "
        "its id, title and link, how it was started, its labels, the servers, whether it succeeded, the counts, how long it took, "
        "and up to ten failures, each with its server, task and error.\n"
        "Set G O R U N public URL, so the links point at the address your team uses, and not the one the webhook was added from."
    ),
    "verify": (
        "With a secret, every post carries an X Gorun Signature two fifty six header: sha two fifty six, equals, and the HMAC of the body with your secret. "
        "It's the same scheme GitHub uses for its own webhooks, so the code may already be in your receiver.\n"
        "Work out the HMAC of the body you received, and compare it in constant time. If it doesn't match, throw the post away."
    ),
    "anywhere": (
        "gorun posts about every run it sees: from the web page, from a token, from a schedule, and from a terminal sending events over NATS. "
        "So one webhook covers every way your team runs things."
    ),
    "outro": (
        "So that's webhooks. Make a token, scope it to its servers and its target, and call it from a push, a pipeline or an alert. "
        "Add a webhook, and your team hears about every run, signed, so you know it came from gorun.\n"
        "Keep tokens in your secrets, and revoke any that leak.\n"
        "Thanks so much for watching, and I'll see you next time!"
    ),
}
