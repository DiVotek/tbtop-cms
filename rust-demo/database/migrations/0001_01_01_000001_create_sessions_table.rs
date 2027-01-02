// The `database` session driver's table (`SESSION_DRIVER=database` in `.env`): sign-out
// deletes the row, so an old session cookie stops working everywhere.
laravel::session::table!();
