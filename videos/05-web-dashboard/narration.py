"""Spoken script, one entry per scene id in build.py. Paragraph breaks ("\n") become longer pauses."""

NARRATION = {
    "intro": (
        "Welcome back! So far, we've used gorun from the terminal. Today, we're going to meet its web dashboard.\n"
        "It lets you run tasks from a browser, watch runs live, browse the history of every run, and edit your tasks and schedules. "
        "It can keep your Gorunfiles in its own database, with every version saved.\n"
        "Same synthetic voice as before. The servers in this demo are stand-ins on one machine that only sleep, "
        "but the dashboard is the real thing."
    ),
    "start": (
        "To start it, run gorun web. That's the whole setup, and it's the main way to use gorun. "
        "It keeps your Gorunfiles in its history database, starting with an empty one called default, and every save is a version. "
        "Already have a Gorunfile in git? Give it the name, and it runs and edits that file instead. "
        "Open localhost, port eight thousand and eighty.\n"
        "It also starts a small NATS server of its own, which is how runs send their events to the dashboard. "
        "So live updates and history just work, with nothing else to install.\n"
        "One important warning. Out of the box, the dashboard has no login, so anyone who can reach the port can edit the Gorunfile. "
        "The startup message says so. Nobody can run tasks until they've signed in, so we'll add a user before we run anything. "
        "Or bind it to localhost with G O R U N address, and reach it through an S S H tunnel."
    ),
    "gorunfiles": (
        "Let's fill it in. Everything about the open Gorunfile is under Set up in the menu, with a tab for each part. "
        "On Servers, adding a server takes its address, its login and its distribution, and you pick its tasks from a list, in the order they should run.\n"
        "On Settings, Import takes a Gorunfile from your computer, or a zip. "
        "It's checked to load before anything changes, and the one before is kept as an earlier version.\n"
        "The All Gorunfiles tab lists every one kept here. We've got two: web, our fleet, and base, with shared tasks. "
        "Web uses base's tasks with an include line, stored, colon colon, base. "
        "Edit a shared task once, and every Gorunfile that includes it gets the change. "
        "And every Gorunfile's schedules run, whichever one is open.\n"
        "Every save is a new version. The Versions page shows what each one changed, and switches back to any of them. "
        "Import also takes a whole repository, so its scripts and files come with the tasks. "
        "And Export as zip downloads a Gorunfile, one file per task, ready to load anywhere. "
        "And if you only want to watch, gorun web dash dash live shows just the Live, Stats, History and Assistant pages."
    ),
    "run": (
        "Let's run something. The Live page is about what's running right now, and it's quiet until something starts. "
        "The Run page asks three things. Where? Tick the servers. What? Their usual tasks, a bundle, or just the tasks you pick. "
        "And how? Check only is a dry run, which changes nothing. The bar at the bottom sums it up, and then you press Run now.\n"
        "The page jumps to Live. At the top, it says in words how things are going, with a ring that fills as tasks finish. "
        "Each run shows how long it's been going, how long it usually takes, and about how long is left. "
        "A task that takes twice its usual time is marked slow. "
        "Open a server to see its tasks, with the one that's running right now.\n"
        "When something fails, it's listed under Needs attention, at the top, and the failed server is marked in red. Here, the smoke test on web three failed. "
        "Stop cancels a run that's still going, and Failures only hides the runs that went fine."
    ),
    "stats": (
        "The Stats page charts the whole history, like a monitoring dashboard. "
        "Pick a time range, or drag across a chart to zoom in. Filter by server, task, who started it, or how it started. "
        "Runs, run duration, success rate and task outcomes share a crosshair, so hovering one shows the same moment on all of them.\n"
        "Further down, the servers and tasks tables sort by any column, and clicking a row filters the whole page by it. "
        "Recent failures and the slowest runs link straight to History."
    ),
    "history": (
        "Every run is saved. The History page lists them newest first, with the result, how long each took, "
        "and who started it. Open one, and you get every server's tasks, slowest first.\n"
        "Open the failed task, and there's the exit code, the error output, and the exact command that ran. "
        "That's the command you can copy, and run by hand on the server. "
        "When gorun recognises the error, there's a likely fix under it. Here, nothing was listening on port eighty.\n"
        "Once you've fixed the cause, press Run again on the failed servers. It runs only what failed or was skipped, on just those servers, with whatever those tasks depend on.\n"
        "To tidy up, tick the runs you don't need, and press Delete selected. "
        "Or trim the history to the newest runs, as many as you want to keep. Both ask first, and never touch a run that's still going."
    ),
    "timeline": (
        "Above the list is the timeline. Drag it, or press the arrows, and the runs slide under a line that stays put. "
        "The run on the line is described below it. Slide past now, and you see what your schedules will run next.\n"
        "Wondering where the time went? Rest the mouse on a run, or press Time spent. "
        "Each server gets a row, with its tasks drawn where they ran, and the three that took the longest are numbered. "
        "Here, that was installing nginx."
    ),
    "map": (
        "The Map page shows your servers by group, each one coloured by how its last run went. "
        "While a run is going, its servers light up, and so do the lines that lead to them.\n"
        "Tap a server for its last few runs, or to run something on just that one. "
        "Run on all opens the Run page, with the whole group ticked."
    ),
    "phone": (
        "And it all works on a phone. The pages you use most sit in a bar at the bottom, under your thumb, "
        "and Menu opens every page, the time zone, signing in, and users. Look, in the same menu, picks a dark or a light theme, or follows your device.\n"
        "History puts each run's time, servers and tasks under its title. And on Stats, tap a chart to see its numbers."
    ),
    "terminal": (
        "And runs from other places show up here too. Start a run from a terminal on the same machine, "
        "or from a C I job that can reach the same NATS server, and it appears on the Live page, and in the history. "
        "So the dashboard can be the one place your team looks."
    ),
    "tasks": (
        "Tasks lists every task, slowest first, with badges for the ones that have a check and a verify. "
        "Open one for its command, its check and its verify, what it depends on, which bundles include it, and which servers run it.\n"
        "Adding or editing a task is one simple form: the command first, then the check and the verify side by side, "
        "and its options together. Depends on is a dropdown. Each task you pick becomes a chip, and its x takes it off. "
        "Files and variables stay folded, until a task has some.\n"
        "A task with a part for each distribution shows every part, so the apt and the dnf commands sit side by side. "
        "Video eleven covers those, with the task library, lint and doctor.\n"
        "Or switch to Raw, and edit the task's own TOML. "
        "The fields are code editors, with colours, and vim keys if you want them. "
        "In Raw, start a line and it lists the keys that table takes, with what each one does. After the equals sign, it offers the values, "
        "like the other tasks for depends on. And in a template, picking range or if writes the whole block, end and all. "
        "Stuck? The question mark next to each page's title opens Help, a tutorial with clips of each step, and cheat sheets for templates, cron and the editor's keys. "
        "With a stored Gorunfile, every save becomes a new version in the database. "
        "With a file, it's written into the file, and comments elsewhere are kept."
    ),
    "schedules": (
        "The Schedules page is where the scheduler shows itself. Each schedule has its target, its timing and its next run. "
        "You can pause one, resume it, or skip just the next run. "
        "Because the dashboard is what runs the scheduler, it needs to stay up for schedules to fire."
    ),
    "assistant": (
        "And there's the Assistant tab: a small language model, trained on gorun, that runs on your own machine. "
        "Or an admin can pick Claude, or any OpenAI compatible API, such as Ollama, under Assistant settings. "
        "It explains failed runs, writes small tasks for you, each with a check and a verify, and sets up schedules.\n"
        "It's experimental, though, and needs a lot more training. It can still make things up, so read everything it writes. "
        "Video ten covers it in detail."
    ),
    "users": (
        "Before we run anything, open the Users page, and add yourself. The first user is an admin, and you're signed in as them. "
        "From then on, anyone can still look around and ask the assistant, but changing things means signing in. "
        "Signed out, every page is view only: the header says so, and every button that would change something is greyed out, with a tooltip saying why. "
        "And running tasks always needs a signed-in user, so every run records who started it.\n"
        "A user can run tasks and edit the Gorunfile. An admin can also manage users, and the assistant's models. "
        "Passwords are kept as bcrypt hashes, in the history database, so with Postgres or MySQL every dashboard on it shares the same users.\n"
        "There's also G O R U N admin password, which signs in as admin, and for an auth proxy in front, G O R U N admins and G O R U N proxy users."
    ),
    "outro": (
        "So that's the dashboard. Start it with gorun web, keep your Gorunfiles in its database, "
        "run and watch from the browser, chart it on Stats, and look back through the history.\n"
        "Remember to add a user, or keep it on a network you trust.\n"
        "Thanks so much for watching, and I'll see you next time!"
    ),
}
