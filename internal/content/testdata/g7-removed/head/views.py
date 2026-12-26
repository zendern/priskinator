from django.contrib.auth.decorators import login_required


def account(request):
    pass


@permission_required("polls.add_choice")
def add_choice(request):
    pass


def public(request):
    pass


def items(user=Depends(get_current_user)):
    pass
