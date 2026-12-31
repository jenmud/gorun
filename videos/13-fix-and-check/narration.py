"""Spoken script, one entry per scene id in build.py. Paragraph breaks ("\n") become longer pauses."""

NARRATION = {
    "intro": (
        "Welcome back! In this video, we'll look before we change anything, fix a step that fails, "
        "and have gorun tell us when a server is no longer how we left it.\n"
        "You only need two ideas. A task is one job, like installing nginx. And a server's tasks run in order, as steps.\n"
        "Same synthetic voice as before. The servers are stand-ins on one machine, but every page is the real thing."
    ),
    "look": (
        "Here's our little shop: three web servers and a database. On the Run page, we tick all four, "
        "and What will run shows a line for each server, with a dot for every step. "
        "Click web three, and there are its steps, in the order they'll run.\n"
        "Before a big change, take a look first. Under How, pick Check only. That's a dry run: it looks at every server, and changes nothing. "
        "Then press Dry run."
    ),
    "dry": (
        "Each step now says one of two things. Already done, so there's nothing to do. Or, will change. "
        "Web one and the database are fine. Web two needs the site's files, and to turn the site on. Web three needs nginx as well.\n"
        "If that's what you expected, press Run five changes. It runs on just the two servers that need it, "
        "and skips the steps that are already done."
    ),
    "fail": (
        "Web two is finished. But web three failed, so it opened by itself. "
        "It installed nginx, then stopped at step three, copying the site's files. The last step didn't run, because it needs that one.\n"
        "You don't have to go looking for the reason. What went wrong shows the error: no space left on device. "
        "And when gorun recognises an error, it adds a likely fix. This disk is full, so we need to free some space."
    ),
    "retry": (
        "So we do that, on web three. Then we come back to the same step, and press Try again from here.\n"
        "It runs that step, and the one after it that didn't finish, in the same list. "
        "Nginx is already installed, so it isn't done twice. And now every step is green.\n"
        "If the mistake is in the task itself, edit the task and save it first. Trying again uses the saved one."
    ),
    "why": (
        "How did gorun know what was already done? Each task has a check. It's a small command that asks: is this done already? "
        "If the answer is yes, the task is skipped. A verify runs after the task, and asks: did it work?\n"
        "Leave them out, and the task still runs. But it runs every time, a dry run can't tell you if it's needed, "
        "and nothing confirms that it worked. So gorun doctor now warns you, and names the tasks. In the browser, that's Check, Your Gorunfile. Here, it's nginx and backup."
    ),
    "add": (
        "Let's fix both. For nginx, the check asks if the package is installed, and the verify asks if nginx is running.\n"
        "The backup is different. We want a new one every time. So we say that, with check equals false, in quotes. "
        "Its verify makes sure the backup file isn't empty.\n"
        "Run the doctor again, and the warnings are gone."
    ),
    "watch": (
        "Now that the checks are there, gorun can use them on its own. A bundle is a named list of tasks. "
        "Edit the one you care about, and turn on, Check regularly that servers still have this. "
        "Under it, you pick when. It starts at every day, seven in the morning, written as a cron pattern, like a schedule's.\n"
        "In the file, watch equals true is enough. Add a time only if you want a different one, like every six hours.\n"
        "gorun web checks once straight away, and then at the time you picked. It only looks, and never changes a server. "
        "The Live page tells you how they are, in one line, and when it looks next. Here, all three web servers are as they should be."
    ),
    "drift": (
        "Then one day, somebody deletes the site's files on web two. The next check notices. "
        "Web two needs one change, and the other servers are fine. Open the line to see which step, "
        "and one button puts it right.\n"
        "You don't have to keep an eye on the page, either. If you've added a webhook, as we did in video twelve, "
        "you get a message, but only when a server newly needs a change. On a good day, it stays quiet."
    ),
    "outro": (
        "So that's how to fix and check. Look first, with Check only. When a step fails, fix the cause, and try again from there. "
        "Give every task a check and a verify. And let gorun look regularly, so you don't have to.\n"
        "Start with one bundle you care about. Thanks so much for watching, and I'll see you next time!"
    ),
}
